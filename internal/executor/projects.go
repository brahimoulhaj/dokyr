package executor

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
)

// Bridges and overlays have distinct names so that a live bridge can stay
// connected while the owner upgrades a standalone host to hybrid mode.
type projectNet struct {
	name, id string
	internal bool
	overlay  bool
}

func (d *Docker) projectLabel() string { return d.prefix + ".project" }
func (d *Docker) projectName(key string, overlay bool) string {
	name := d.prefix + "-project-" + strings.ToLower(key)
	if overlay {
		name += "-swarm"
	}
	return name
}

// projectKey is the key in the name of a project network; "" for another network.
func (d *Docker) projectKey(name string) string {
	key, ok := strings.CutPrefix(name, d.prefix+"-project-")
	if !ok {
		return ""
	}
	return strings.ToUpper(strings.TrimSuffix(key, "-swarm"))
}

// Only the manager creates networks. Never fall back to the shared network
// when provisioning fails or another Docker user has taken the name.
func (d *Docker) ensureProject(ctx context.Context, key string, overlay bool) (projectNet, error) {
	d.projects.Lock()
	defer d.projects.Unlock()
	name := d.projectName(key, overlay)
	driver := "bridge"
	inspect := client.NetworkInspectOptions{}
	if overlay {
		driver = "overlay"
		inspect.Scope = "swarm"
	}
	ready, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	created := ""
	for {
		r, err := d.cli.NetworkInspect(ready, name, inspect)
		if err == nil {
			n := r.Network
			owned := n.Labels[d.projectLabel()] == key && n.Labels[d.labelManaged()] == "true"
			matches := n.Name == name && n.Driver == driver && (!overlay || n.Attachable)
			if owned && matches && n.ID != "" && (created == "" || n.ID == created) {
				net := projectNet{name, n.ID, n.Internal, overlay}
				return net, d.connectGateways(ctx, net)
			}
			if created == "" || n.ID != created || !overlay || (n.Driver != "" && n.Driver != driver) {
				return projectNet{}, fmt.Errorf("unexpected Docker network %q", name)
			}
		} else if !cerrdefs.IsNotFound(err) {
			return projectNet{}, err
		} else if created == "" {
			opts := client.NetworkCreateOptions{
				Driver: driver, Attachable: overlay,
				Labels: map[string]string{d.labelManaged(): "true", d.projectLabel(): key},
			}
			if !overlay {
				info, err := d.cli.Info(ready, client.InfoOptions{})
				if err != nil {
					return projectNet{}, err
				}
				// OrbStack routes between ordinary bridges by IP, even when
				// Docker DNS is separate. Remove the host gateway there.
				if info.Info.OperatingSystem == "OrbStack" {
					opts.Internal = true
					opts.Options = map[string]string{"com.docker.network.bridge.gateway_mode_ipv4": "isolated"}
				}
			}
			if overlay { // its addresses come from the ranges of the Swarm
				res, err := d.cli.NetworkCreate(ready, name, opts)
				if err != nil {
					return projectNet{}, err
				}
				created = res.ID
			} else if created, err = d.createBridge(ready, name, opts); err != nil {
				return projectNet{}, err
			}
			continue
		}
		select {
		case <-ready.Done():
			return projectNet{}, ready.Err()
		case <-time.After(150 * time.Millisecond):
		}
	}
}

// Only these built-ins are shared across workload networks. In particular,
// auxiliary services like Adminer keep their own explicit access rules.
var platformServices = map[string]string{
	"s3": "object-store", "registry": "registry", "mail": "mail", "powerdns": "powerdns",
}

func (d *Docker) platformResource(name string) string {
	if !strings.HasPrefix(name, d.prefix+"-") {
		return ""
	}
	return platformServices[strings.TrimPrefix(name, d.prefix+"-")]
}

// Infrastructure keeps its original default route. Workloads never receive
// this extra attachment to infrastructure or another project's network.
func (d *Docker) connectGateway(ctx context.Context, net projectNet, id string, kind Kind) error {
	if id == "" {
		return nil
	}
	r, err := d.cli.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
	resource := d.platformResource(id)
	if resource != "" && cerrdefs.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	c := r.Container
	if c.NetworkSettings == nil || c.Config == nil {
		return errors.New("gateway has no network settings")
	}
	if kind != "" && (c.Config.Labels[d.labelManaged()] != "true" || c.Config.Labels[d.labelKind()] != string(kind)) {
		return fmt.Errorf("unmanaged gateway %q", id)
	}
	var aliases []string
	if resource != "" {
		if c.Config.Labels[d.labelResource()] != resource {
			return fmt.Errorf("unexpected platform service %q", id)
		}
		if c.State == nil || !c.State.Running {
			return nil
		}
		if ep := c.NetworkSettings.Networks[d.network]; ep != nil {
			aliases = ep.Aliases
		}
	}
	if ep := c.NetworkSettings.Networks[net.name]; ep != nil {
		if ep.NetworkID != net.id {
			return errors.New("project network changed")
		}
		return nil
	}
	_, err = d.cli.NetworkConnect(ctx, net.id, client.NetworkConnectOptions{Container: c.ID, EndpointConfig: &network.EndpointSettings{Aliases: aliases, GwPriority: -1}})
	return err
}

func (d *Docker) connectGateways(ctx context.Context, net projectNet) error {
	if err := d.connectGateway(ctx, net, d.panel, ""); err != nil {
		return fmt.Errorf("connect panel: %w", err)
	}
	if err := d.connectGateway(ctx, net, d.proxy, KindProxy); err != nil {
		return fmt.Errorf("connect proxy: %w", err)
	}
	if d.proxy != "" {
		for suffix := range platformServices {
			if err := d.connectGateway(ctx, net, d.prefix+"-"+suffix, KindService); err != nil {
				return err
			}
		}
	}
	return nil
}

func (d *Docker) projectNetworks(ctx context.Context, key string) ([]projectNet, error) {
	filter := d.projectLabel()
	if key != "" {
		filter += "=" + key
	}
	list, err := d.cli.NetworkList(ctx, client.NetworkListOptions{Filters: make(client.Filters).Add("label", filter)})
	if err != nil {
		return nil, err
	}
	var nets []projectNet
	for _, n := range list.Items {
		project := n.Labels[d.projectLabel()]
		if project == "" || (key != "" && key != project) || n.Labels[d.labelManaged()] != "true" || n.Name != d.projectName(project, n.Driver == "overlay") {
			continue
		}
		if n.Driver != "bridge" && !(n.Driver == "overlay" && n.Attachable) {
			continue
		}
		nets = append(nets, projectNet{n.Name, n.ID, n.Internal, n.Driver == "overlay"})
	}
	return nets, nil
}

// RestoreProjectNetworks reconnects a replaced panel or proxy before traffic switches.
func (d *Docker) RestoreProjectNetworks(ctx context.Context) error {
	d.projects.Lock()
	defer d.projects.Unlock()
	nets, err := d.projectNetworks(ctx, "")
	if err != nil {
		return err
	}
	var errs []error
	for _, net := range nets {
		if net.overlay && d.SwarmError() != nil {
			continue // the proxy must still serve what does not need Swarm
		}
		if err := d.connectGateways(ctx, net); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", net.name, err))
		}
	}
	return errors.Join(errs...)
}

// ConnectAdminer grants the authenticated database gateway access on demand.
func (d *Docker) ConnectAdminer(ctx context.Context, key string) error {
	if key == "" {
		return errors.New("project required")
	}
	d.projects.Lock()
	defer d.projects.Unlock()
	nets, err := d.projectNetworks(ctx, key)
	if err != nil {
		return err
	}
	for _, net := range nets {
		if err := d.connectGateway(ctx, net, d.prefix+"-adminer", KindService); err != nil {
			return err
		}
	}
	return nil
}

// RemoveProjectNetworks is called after the empty project has been deleted.
// Never force a disconnect of an application or an unknown endpoint.
func (d *Docker) RemoveProjectNetworks(ctx context.Context, key string) error {
	if key == "" {
		return errors.New("project required")
	}
	d.projects.Lock()
	defer d.projects.Unlock()
	nets, err := d.projectNetworks(ctx, key)
	if err != nil {
		return err
	}
	for _, net := range nets {
		// An app moved to another project stays on this network until its next deployment:
		// taking the proxy off first would cut it off, and then fail to remove the network.
		users, err := d.cli.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: make(client.Filters).Add("network", net.id)})
		if err != nil {
			return err
		}
		var guests []string
		for _, c := range users.Items {
			kind := Kind(c.Labels[d.labelKind()])
			if kind == KindDatabase && c.NetworkSettings != nil && d.guest(c.Labels, c.NetworkSettings.Networks, key) {
				guests = append(guests, c.ID)
				continue
			}
			if kind == KindApp || kind == KindDatabase {
				return fmt.Errorf("network %s is still used by a workload", net.name)
			}
		}
		// Shared databases only visit: they keep their own network. A stopped one leaves
		// too, or it could not start again once this network is gone.
		for _, id := range guests {
			if err := d.leave(ctx, id, net.name); err != nil {
				return err
			}
		}
		gateways := []string{d.panel, d.proxy, d.prefix + "-adminer"}
		for suffix := range platformServices {
			gateways = append(gateways, d.prefix+"-"+suffix)
		}
		for _, id := range gateways {
			if id == "" {
				continue
			}
			r, err := d.cli.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
			if cerrdefs.IsNotFound(err) {
				continue
			}
			if err != nil {
				return err
			}
			if resource := d.platformResource(id); resource != "" && (r.Container.Config == nil || r.Container.Config.Labels[d.labelResource()] != resource || r.Container.Config.Labels[d.labelManaged()] != "true") {
				continue
			}
			if r.Container.NetworkSettings == nil {
				continue
			}
			if ep := r.Container.NetworkSettings.Networks[net.name]; ep != nil && ep.NetworkID == net.id {
				if _, err := d.cli.NetworkDisconnect(ctx, net.id, client.NetworkDisconnectOptions{Container: r.Container.ID}); err != nil {
					return err
				}
			}
		}
		if _, err := d.cli.NetworkRemove(ctx, net.id, client.NetworkRemoveOptions{}); err != nil {
			return err
		}
	}
	return nil
}
