package executor

import (
	"context"
	"errors"
	"fmt"
	"slices"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
)

// A shared database is a guest on the networks of the apps that may reach it: its container
// has one more endpoint on each. The apps stay apart, as a container routes nothing between
// its networks for them. Its own network is the one in its project label, which CreateContainer
// writes; every other project network it is on is one it visits.

// guest tells whether a database container only visits the network with this key: it is
// still on its own one, and that is another.
func (d *Docker) guest(labels map[string]string, nets map[string]*network.EndpointSettings, key string) bool {
	return key != "" && key != labels[d.projectLabel()] && d.atHome(labels, nets)
}

// atHome tells whether a container is on the project network its label names. One that is
// not was moved by a project migration, and visits no network.
func (d *Docker) atHome(labels map[string]string, nets map[string]*network.EndpointSettings) bool {
	home := labels[d.projectLabel()]
	return home != "" && (nets[d.projectName(home, false)] != nil || nets[d.projectName(home, true)] != nil)
}

// leave takes a container off a network. One it is not on any more is not an error.
func (d *Docker) leave(ctx context.Context, id, name string) error {
	_, err := d.cli.NetworkDisconnect(ctx, name, client.NetworkDisconnectOptions{Container: id, Force: true})
	if err == nil || cerrdefs.IsNotFound(err) {
		return nil
	}
	// Docker answers a container that is not on the network with more than one kind of
	// error: look at the container instead.
	r, inspectErr := d.cli.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
	if cerrdefs.IsNotFound(inspectErr) {
		return nil
	}
	if inspectErr == nil && r.Container.NetworkSettings != nil && r.Container.NetworkSettings.Networks[name] == nil {
		return nil
	}
	return fmt.Errorf("leave network %s: %w", name, err)
}

// ShareDatabase makes a database container a guest on exactly the project networks with
// these keys, next to its own: it joins the missing ones and leaves every other. It never
// creates a network: an app without one yet has no container to reach the database from,
// and its deployment calls this again. The container may be stopped. ErrNotFound when
// there is none.
//
// One network that fails does not keep the others from being connected.
func (d *Docker) ShareDatabase(ctx context.Context, name, resource string, keys []string) error {
	if d.isService(name) || d.manager != nil {
		return errors.New("only a database container on the manager can be shared")
	}
	d.migration.RLock()
	defer d.migration.RUnlock()
	d.projects.Lock()
	defer d.projects.Unlock()
	r, err := d.cli.ContainerInspect(ctx, name, client.ContainerInspectOptions{})
	if err != nil {
		return fmt.Errorf("inspect container %s: %w", name, wrapNotFound(err))
	}
	c := r.Container
	if c.Config == nil || c.NetworkSettings == nil {
		return errors.New("the database container has no network settings")
	}
	labels := c.Config.Labels
	if labels[d.labelManaged()] != "true" || labels[d.labelKind()] != string(KindDatabase) || labels[d.labelResource()] != resource {
		return fmt.Errorf("%s is not the container of this database", name)
	}
	home, on := labels[d.projectLabel()], c.NetworkSettings.Networks
	visited := func(name string) bool { return d.guest(labels, on, d.projectKey(name)) }
	if len(keys) == 0 && !slices.ContainsFunc(names(on), visited) {
		return nil
	}
	if !d.atHome(labels, on) {
		return errors.New("the database is not on a network of its own")
	}
	nets, err := d.projectNetworks(ctx, "")
	if err != nil {
		return err
	}
	var errs []error
	wanted := map[string]bool{}
	for _, net := range nets {
		key := d.projectKey(net.name)
		if key == home || !slices.Contains(keys, key) {
			continue
		}
		wanted[net.name] = true
		if net.overlay && d.SwarmError() != nil {
			errs = append(errs, fmt.Errorf("%s: %w", net.name, d.SwarmError()))
			continue
		}
		if ep := on[net.name]; ep != nil {
			if ep.NetworkID == net.id || ep.NetworkID == "" {
				continue
			}
			// Same name, another network: the one it was on has been removed since.
			if err := d.leave(ctx, c.ID, net.name); err != nil {
				errs = append(errs, err)
				continue
			}
		}
		// No alias: only the container's own name, which no app can have. The default
		// route stays on its own network.
		if _, err := d.cli.NetworkConnect(ctx, net.id, client.NetworkConnectOptions{Container: c.ID, EndpointConfig: &network.EndpointSettings{GwPriority: -1}}); err != nil {
			errs = append(errs, fmt.Errorf("join network %s: %w", net.name, err))
		}
	}
	for _, n := range names(on) {
		if visited(n) && !wanted[n] {
			if err := d.leave(ctx, c.ID, n); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

func names(nets map[string]*network.EndpointSettings) []string {
	out := make([]string, 0, len(nets))
	for name := range nets {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}
