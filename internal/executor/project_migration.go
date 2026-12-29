package executor

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
)

// Container labels cannot be changed in place. Use actual endpoints after
// a live migration, including after daemon and panel restarts. A shared database is on
// several project networks: its own is the one its label names (see ShareDatabase).
func (d *Docker) readProjectNetworks(c *Container, nets map[string]*network.EndpointSettings) {
	home := c.Labels[d.projectLabel()]
	c.ProjectNetwork = ""
	for name := range nets {
		if key := d.projectKey(name); key != "" && (c.ProjectNetwork == "" || key == home) {
			c.ProjectNetwork = key
		}
	}
	c.Moved = c.ProjectNetwork != home
	c.DualNetwork = c.ProjectNetwork != "" && (nets[d.network] != nil || nets[d.network+"-swarm"] != nil)
}

type NetworkScope struct {
	Project   string
	Apps      map[string]string // app ID -> current deployment ID
	Databases map[string]string // instance ID -> worker or empty for manager
}
type NetworkPlan struct {
	Containers     int      `json:"containers"`
	Services       int      `json:"services"`
	Redeploy       []string `json:"redeploy"`
	IsolatedBridge bool     `json:"isolated_bridge"`
}
type networkMember struct {
	host      *Docker
	id        string
	endpoints map[string]*network.EndpointSettings
}

// MigrateProject checks actual Docker membership on each pass. A nil commit is
// a read-only preview. Adding endpoints and dropping old ones are separate
// operator actions. Never remove an old endpoint without checking its replacement.
func (w *Workers) MigrateProject(ctx context.Context, scope NetworkScope, private bool, phase string, commit func(NetworkPlan) error) (NetworkPlan, error) {
	d := w.Manager
	d.migration.Lock()
	defer d.migration.Unlock()
	plan := NetworkPlan{Redeploy: []string{}}
	if err := d.SwarmError(); err != nil {
		return plan, err
	}
	var members []networkMember
	seen := map[string]bool{}
	overlay := d.cluster().manager != ""
	if !overlay {
		info, err := d.cli.Info(ctx, client.InfoOptions{})
		if err != nil {
			return plan, err
		}
		plan.IsolatedBridge = info.Info.OperatingSystem == "OrbStack"
	}
	inspect := func(host *Docker, c Container) error {
		if !c.Running {
			return fmt.Errorf("start %s before changing its network", c.Name)
		}
		if host.isService(c.ID) {
			svc, err := host.ownedService(ctx, c.ID)
			if err != nil {
				return err
			}
			plan.Services++
			networks := svc.Spec.TaskTemplate.Networks
			if len(networks) < 1 || len(networks) > 2 {
				return errors.New("unexpected service networks")
			}
			shared, local := false, false
			for _, a := range networks {
				if a.Target == d.cluster().network {
					shared = true
					continue
				}
				n, err := d.cli.NetworkInspect(ctx, a.Target, client.NetworkInspectOptions{Scope: "swarm"})
				if err != nil {
					return err
				}
				if n.Network.Name != d.projectName(scope.Project, true) || n.Network.Labels[d.projectLabel()] != scope.Project || n.Network.Labels[d.labelManaged()] != "true" {
					return errors.New("unexpected service network")
				}
				local = true
			}
			if phase == "prepare" && !(shared && local) || phase == "switch" && (local != private || shared == private) {
				plan.Redeploy = append(plan.Redeploy, c.ResourceID)
			}
			return nil
		}
		r, err := host.cli.ContainerInspect(ctx, c.ID, client.ContainerInspectOptions{})
		if err != nil {
			return err
		}
		x := r.Container
		if x.NetworkSettings == nil || x.Config == nil || x.Config.Labels[host.labelManaged()] != "true" || x.Config.Labels[host.labelResource()] != c.ResourceID {
			return errors.New("unverified project container")
		}
		if plan.IsolatedBridge && private && x.HostConfig != nil && len(x.HostConfig.PortBindings) > 0 {
			return errors.New("OrbStack isolated bridges do not support published ports. Remove public ports before migration")
		}
		nets := x.NetworkSettings.Networks
		if len(nets) == 0 {
			return errors.New("missing project network")
		}
		for name, ep := range nets {
			if ep == nil || ep.NetworkID == "" {
				return errors.New("unavailable network endpoint")
			}
			switch name {
			case d.network, d.network + "-swarm", d.projectName(scope.Project, false), d.projectName(scope.Project, true):
			default:
				return fmt.Errorf("%s has an unmanaged network", c.Name)
			}
		}
		members = append(members, networkMember{host, c.ID, nets})
		plan.Containers++
		return nil
	}
	list, err := d.ListContainers(ctx)
	if err != nil {
		return plan, err
	}
	for _, c := range list {
		switch c.Kind {
		case KindApp:
			dep, ok := scope.Apps[c.ResourceID]
			if !ok {
				continue
			}
			if dep == "" || c.Labels["deployment"] != dep {
				return plan, errors.New("wait for previous deployments to drain")
			}
			if c.Labels["process"] == "" {
				seen[c.ResourceID] = true
			}
		case KindDatabase:
			if _, ok := scope.Databases[c.ResourceID]; !ok {
				continue
			}
			seen[c.ResourceID] = true
		default:
			continue
		}
		if err := inspect(d, c); err != nil {
			return plan, err
		}
	}
	for id, dep := range scope.Apps {
		if dep != "" && !seen[id] {
			return plan, errors.New("a deployed app is unavailable")
		}
	}
	for id, worker := range scope.Databases {
		name := d.prefix + "-db-" + strings.ToLower(id)
		host := d
		if worker != "" {
			host, err = w.Host(ctx, worker)
			if err != nil {
				return plan, err
			}
		}
		c, err := host.InspectContainer(ctx, name)
		if err != nil || c.ResourceID != id || c.Kind != KindDatabase {
			return plan, errors.New("a database is unavailable")
		}
		if worker != "" {
			if err := inspect(host, c); err != nil {
				return plan, err
			}
		} else if !seen[id] {
			return plan, errors.New("missing managed database")
		}
	}
	if commit == nil {
		return plan, nil
	}
	if len(plan.Redeploy) > 0 {
		return plan, errors.New("redeploy the listed Swarm apps before continuing")
	}
	if len(members) == 0 && plan.Services == 0 {
		return plan, commit(plan)
	}
	if err := d.EnsureNetwork(ctx); err != nil {
		return plan, err
	}
	dest := d.network
	destID := d.cluster().network
	if overlay && d.Hybrid() {
		dest += "-swarm"
	}
	if private {
		n, err := d.ensureProject(ctx, scope.Project, overlay)
		if err != nil {
			return plan, err
		}
		dest, destID = n.name, n.id
	} else if !overlay {
		n, err := d.cli.NetworkInspect(ctx, dest, client.NetworkInspectOptions{})
		if err != nil {
			return plan, err
		}
		destID = n.Network.ID
	}
	// For multiple services, first deploy all of them on both overlays.
	if phase == "" && plan.Services > 1 {
		return plan, commit(plan)
	}
	err = changeEndpoints(ctx, members, dest, destID, phase == "switch", func() error { return commit(plan) })
	return plan, err
}

func changeEndpoints(ctx context.Context, members []networkMember, dest, destID string, finish bool, commit func() error) (retErr error) {
	if destID == "" {
		return errors.New("missing destination network")
	}
	for _, m := range members {
		ep := m.endpoints[dest]
		if ep == nil && finish || ep != nil && ep.NetworkID != destID {
			return errors.New("destination endpoint is missing or changed. Recheck project networking")
		}
	}
	var undo []func(context.Context) error
	defer func() {
		if retErr == nil {
			return
		}
		rollback, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
		for i := len(undo) - 1; i >= 0; i-- {
			if err := undo[i](rollback); err != nil {
				retErr = errors.Join(retErr, fmt.Errorf("restore endpoint: %w", err))
			}
		}
	}()
	for _, m := range members {
		cli := m.host.cli
		if m.endpoints[dest] == nil {

			aliases := []string{}
			for _, ep := range m.endpoints {
				if len(ep.Aliases) > len(aliases) {
					aliases = ep.Aliases
				}
			}
			_, err := cli.NetworkConnect(ctx, destID, client.NetworkConnectOptions{Container: m.id, EndpointConfig: &network.EndpointSettings{Aliases: aliases, GwPriority: -1}})
			if err != nil {
				return err
			}
			undo = append(undo, func(ctx context.Context) error {
				_, err := cli.NetworkDisconnect(ctx, destID, client.NetworkDisconnectOptions{Container: m.id})
				return err
			})
			r, err := cli.ContainerInspect(ctx, m.id, client.ContainerInspectOptions{})
			if err != nil {
				return err
			}
			if r.Container.NetworkSettings == nil {
				return errors.New("missing network settings")
			}
			if ep := r.Container.NetworkSettings.Networks[dest]; ep == nil || ep.NetworkID != destID {
				return errors.New("could not verify new endpoint")
			}
		}
		if !finish {
			continue
		}
		for name, ep := range m.endpoints {
			if name == dest {
				continue
			}
			_, err := cli.NetworkDisconnect(ctx, ep.NetworkID, client.NetworkDisconnectOptions{Container: m.id})
			if err != nil {
				return err
			}
			undo = append(undo, func(ctx context.Context) error {
				_, err := cli.NetworkConnect(ctx, ep.NetworkID, client.NetworkConnectOptions{Container: m.id, EndpointConfig: &network.EndpointSettings{Aliases: ep.Aliases, GwPriority: ep.GwPriority}})
				return err
			})
		}
	}
	return commit()
}
