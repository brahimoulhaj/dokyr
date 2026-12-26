package executor

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/client"
)

// EnableSwarm validates installer-owned infrastructure without changing daemon membership.
func (d *Docker) EnableSwarm(ctx context.Context) error {
	return d.enableNetwork(ctx, d.network, "", nil)
}

func (d *Docker) enableNetwork(ctx context.Context, name, expected string, before func(string) error) error {
	nodes, err := d.cli.NodeList(ctx, client.NodeListOptions{})
	if err != nil {
		return err
	}
	var manager string
	for _, node := range nodes.Items {
		if node.Spec.Role == swarm.NodeRoleWorker && node.ManagerStatus == nil {
			continue
		}
		if manager != "" || node.ManagerStatus == nil || !node.ManagerStatus.Leader {
			return errors.New("expected a single Swarm manager")
		}
		manager = node.ID
	}
	if manager == "" {
		return errors.New("expected a single Swarm manager")
	}
	// A newly created overlay can appear in Docker before the manager has
	// populated its driver and attachable flag.
	ready, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	for {
		n, err := d.cli.NetworkInspect(ready, name, client.NetworkInspectOptions{Scope: "swarm"})
		if err == nil {
			if n.Network.ID != "" && n.Network.Driver == "overlay" && n.Network.Attachable {
				if expected != "" && expected != n.Network.ID {
					return errors.New("Swarm overlay was replaced")
				}
				if before != nil {
					if err := before(n.Network.ID); err != nil {
						return err
					}
				}
				d.swarm.Store(&cluster{network: n.Network.ID, manager: manager, hybrid: name != d.network})
				return nil
			}
			err = fmt.Errorf("%s must be an attachable overlay network (driver %q, attachable %t)", name, n.Network.Driver, n.Network.Attachable)
		} else if !errors.Is(wrapNotFound(err), ErrNotFound) {
			return err
		}
		select {
		case <-ready.Done():
			return fmt.Errorf("waiting for Swarm network: %w: %w", ready.Err(), err)
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func (d *Docker) isService(name string) bool {
	c := d.cluster()
	return (c.manager != "" || c.err != nil) && (strings.HasPrefix(name, "swarm-app-") || strings.HasPrefix(name, "swarm-db-"))
}

func serviceKind(name string) Kind {
	if strings.HasPrefix(name, "swarm-db-") {
		return KindDatabase
	}
	return KindApp
}

// Keep identity labels on the service only. Task containers are disposable and
// must never be independently adopted or removed by deployment cleanup.
func (d *Docker) createService(ctx context.Context, s ContainerSpec, labels map[string]string, env []string, target string) (string, error) {
	if !d.isService(s.Name) || s.Kind != serviceKind(s.Name) || len(s.Ports)+len(s.ExtraHosts) > 0 {
		return "", errors.New("unsupported Swarm workload")
	}
	database := s.Kind == KindDatabase
	if database && (s.Replicas != 1 || s.Placement != "" || len(s.Mounts) != 1 || s.Name != "swarm-db-"+strings.ToLower(s.ResourceID)) {
		return "", errors.New("a database requires one manager replica and its local volume")
	}
	var mounts []mount.Mount
	for _, m := range s.Mounts {
		if m.Volume == "" || m.Source != "" || m.SubPath != "" || m.VolumeFile || s.Replicas != 1 || (!database && !strings.HasPrefix(s.Placement, "worker:")) {
			return "", errors.New("persistent services require one pinned worker and named volumes")
		}
		mounts = append(mounts, mount.Mount{Type: mount.TypeVolume, Source: m.Volume, Target: m.Target, ReadOnly: m.ReadOnly})
	}
	labels[d.prefix+".replicas"] = strconv.Itoa(s.Replicas)
	placement := &swarm.Placement{Constraints: []string{"node.id==" + d.cluster().manager}}
	var auth string
	if s.Placement != "" {
		var err error
		placement, s.Image, auth, err = d.remoteSpec(ctx, s)
		if err != nil {
			return "", err
		}
	}
	zero := uint64(0)
	spec := swarm.ServiceSpec{
		Annotations: swarm.Annotations{Name: s.Name, Labels: labels},
		Mode:        swarm.ServiceMode{Replicated: &swarm.ReplicatedService{Replicas: &zero}},
		TaskTemplate: swarm.TaskSpec{
			ContainerSpec: &swarm.ContainerSpec{Image: s.Image, Env: env, Command: s.Entrypoint, Args: s.Command, User: s.User, Groups: s.Groups, Mounts: mounts},
			Networks:      []swarm.NetworkAttachmentConfig{{Target: target, Aliases: s.Aliases}},
			Placement:     placement,
			LogDriver:     &swarm.Driver{Name: logDriver, Options: logOptions()},
			Resources:     &swarm.ResourceRequirements{Limits: &swarm.Limit{NanoCPUs: int64(s.CPUs * 1e9), MemoryBytes: s.MemoryMB << 20}},
		},
	}
	if database {
		grace := 30 * time.Second
		spec.TaskTemplate.ContainerSpec.StopGracePeriod = &grace
	}
	if s.DualNetwork {
		if s.ProjectNetwork == "" {
			return "", errors.New("missing migration network")
		}
		spec.TaskTemplate.Networks = append(spec.TaskTemplate.Networks, swarm.NetworkAttachmentConfig{Target: d.cluster().network, Aliases: s.Aliases})
	}
	if s.ProjectNetwork != "" {
		spec.TaskTemplate.ContainerSpec.CapabilityDrop = []string{"CAP_NET_RAW"}
	}
	_, err := d.cli.ServiceCreate(ctx, client.ServiceCreateOptions{Spec: spec, EncodedRegistryAuth: auth})
	if err != nil {
		return "", err
	}
	return s.Name, nil
}

func (d *Docker) ownedService(ctx context.Context, name string) (swarm.Service, error) {
	r, err := d.cli.ServiceInspect(ctx, name, client.ServiceInspectOptions{})
	if err != nil {
		return swarm.Service{}, d.serviceError(wrapNotFound(err))
	}
	s := r.Service
	if s.Spec.Name != name || s.Spec.Labels[d.labelManaged()] != "true" || s.Spec.Labels[d.labelKind()] != string(serviceKind(s.Spec.Name)) || s.Spec.Mode.Replicated == nil {
		return swarm.Service{}, ErrNotFound
	}
	return s, nil
}

func (d *Docker) removeService(ctx context.Context, name string) error {
	s, err := d.ownedService(ctx, name)
	if err == nil {
		_, err = d.cli.ServiceRemove(ctx, s.ID, client.ServiceRemoveOptions{})
	}
	if errors.Is(wrapNotFound(err), ErrNotFound) {
		return nil
	}
	return err
}

func (d *Docker) scaleService(ctx context.Context, name string, start bool) error {
	s, err := d.ownedService(ctx, name)
	if err != nil {
		return err
	}
	var count uint64
	if start {
		count, err = strconv.ParseUint(s.Spec.Labels[d.prefix+".replicas"], 10, 64)
		if err != nil || count == 0 || (serviceKind(name) == KindDatabase && count != 1) {
			return errors.New("invalid Swarm replica count")
		}
	}
	// Swarm may allocate the service VIP between creation and the first
	// scale operation. Refresh the version and spec only on that conflict.
	id := s.ID
	for attempt := 0; ; attempt++ {
		if old := s.Spec.Mode.Replicated.Replicas; start && old != nil && *old == 0 {
			// Services made before the limit get it here, when no task has to restart for it.
			s.Spec.TaskTemplate.LogDriver = &swarm.Driver{Name: logDriver, Options: logOptions()}
		}
		s.Spec.Mode.Replicated.Replicas = &count
		_, err = d.cli.ServiceUpdate(ctx, id, client.ServiceUpdateOptions{Version: s.Version, Spec: s.Spec})
		if err == nil {
			break
		}
		if attempt >= 4 || !strings.Contains(err.Error(), "update out of sequence") {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond << attempt):
		}
		s, err = d.ownedService(ctx, name)
		if err != nil {
			return err
		}
		if s.ID != id {
			return ErrNotFound
		}
	}
	// Container starts are synchronous to the deployer. Wait for convergence
	// before the app's normal readiness checks and Caddy switch.
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		c, err := d.inspectService(ctx, name)
		if err != nil {
			return err
		}
		if start && c.Running {
			return nil
		}
		if !start && c.State == "exited" {
			if left, err := d.taskMayRun(ctx, id); err != nil || !left {
				return err
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for %s to reach %d replicas: %w", name, count, ctx.Err())
		case <-ticker.C:
		}
	}
}

// taskMayRun reports whether a container of the service can still be running. The service's
// own count leaves out a task that is starting, which it is until its health check passes.
func (d *Docker) taskMayRun(ctx context.Context, serviceID string) (bool, error) {
	tasks, err := d.cli.TaskList(ctx, client.TaskListOptions{Filters: make(client.Filters).Add("service", serviceID)})
	if err != nil {
		return true, err
	}
	for _, t := range tasks.Items {
		if t.Status.State == swarm.TaskStateStarting || t.Status.State == swarm.TaskStateRunning {
			return true, nil
		}
	}
	return false, nil
}

func (d *Docker) services(ctx context.Context, name string) ([]Container, error) {
	filters := make(client.Filters).Add("label", d.labelManaged()+"=true")
	if name != "" {
		filters = filters.Add("name", name)
	}
	r, err := d.cli.ServiceList(ctx, client.ServiceListOptions{Filters: filters, Status: true})
	if err != nil {
		return nil, err
	}
	var out []Container
	for _, s := range r.Items {
		if !d.isService(s.Spec.Name) || name != "" && s.Spec.Name != name || s.Spec.Labels[d.labelKind()] != string(serviceKind(s.Spec.Name)) || s.Spec.TaskTemplate.ContainerSpec == nil {
			continue
		}
		c := Container{Name: s.Spec.Name, ID: s.Spec.Name, CreatedAt: s.CreatedAt, Image: s.Spec.TaskTemplate.ContainerSpec.Image, State: "starting"}
		d.applyLabels(&c, s.Spec.Labels)
		mode := s.Spec.Mode.Replicated
		if status := s.ServiceStatus; mode != nil && mode.Replicas != nil && status != nil && *mode.Replicas == status.DesiredTasks && status.DesiredTasks == status.RunningTasks {
			c.State = "exited"
			if status.RunningTasks > 0 {
				c.State = "running"
				c.Running = true
			}
		}
		out = append(out, c)
	}
	return out, nil
}

func (d *Docker) inspectService(ctx context.Context, name string) (Container, error) {
	list, err := d.services(ctx, name)
	if err == nil && len(list) == 0 {
		err = ErrNotFound
	}
	if err != nil {
		return Container{}, d.serviceError(err)
	}
	return list[0], nil
}

func (d *Docker) runningTask(ctx context.Context, name string) (string, error) {
	s, err := d.ownedService(ctx, name)
	if err != nil {
		return "", err
	}
	tasks, err := d.cli.TaskList(ctx, client.TaskListOptions{Filters: make(client.Filters).Add("service", s.ID)})
	if err != nil {
		return "", err
	}
	for _, t := range tasks.Items {
		if t.NodeID == d.cluster().manager && t.Status.State == swarm.TaskStateRunning && t.Status.ContainerStatus != nil {
			return t.Status.ContainerStatus.ContainerID, nil
		}
	}
	return "", errors.New("this operation requires a running replica on the manager")
}

// ProbeTargets bypasses the service VIP so a healthy replica cannot mask a bad one.
func (d *Docker) ProbeTargets(ctx context.Context, name string) ([]string, error) {
	if !d.isService(name) {
		return []string{name}, nil
	}
	s, err := d.ownedService(ctx, name)
	if err != nil {
		return nil, err
	}
	tasks, err := d.cli.TaskList(ctx, client.TaskListOptions{Filters: make(client.Filters).Add("service", s.ID)})
	if err != nil {
		return nil, err
	}
	var targets []string
	networks := s.Spec.TaskTemplate.Networks
	if len(networks) != 1 && !(len(networks) == 2 && s.Spec.Labels[d.projectLabel()] != "") {
		return nil, errors.New("unexpected service networks")
	}
	target := networks[0].Target
	for _, t := range tasks.Items {
		if t.DesiredState != swarm.TaskStateRunning || t.Status.State != swarm.TaskStateRunning {
			continue
		}
		for _, a := range t.NetworksAttachments {
			if a.Network.ID == target && len(a.Addresses) > 0 {
				targets = append(targets, a.Addresses[0].Addr().String())
				break
			}
		}
	}
	count := s.Spec.Mode.Replicated.Replicas
	if count == nil || len(targets) == 0 || uint64(len(targets)) != *count {
		return nil, errors.New("waiting for all Swarm replica addresses")
	}
	return targets, nil
}
