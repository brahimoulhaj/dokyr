package executor

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"strings"

	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/client"
)

type cluster struct {
	manager, network string
	hybrid           bool
	err              error // set while this installation's Swarm cannot be used
}

// ErrSwarmUnavailable: this installation uses Swarm, but its manager or overlay network
// is not usable now.
var ErrSwarmUnavailable = errors.New("Docker Swarm is unavailable")

// SuspendSwarm records that this installation uses Swarm but could not connect to it, so
// the panel can run without it. Until EnableSwarm or RestoreHybrid succeeds, workloads are
// not created and their services are never reported as missing: taking the host for a
// standalone one would start a second copy of a Swarm database on the same volume.
func (d *Docker) SuspendSwarm(hybrid bool, cause error) {
	d.SetSwarmRepair(errRepairPending) // first: no moment may look healthy in between
	d.swarm.Store(&cluster{hybrid: hybrid, err: fmt.Errorf("%w: %w", ErrSwarmUnavailable, cause)})
}

var errRepairPending = errors.New("containers and the proxy are being reconnected")

// SwarmRepair says what is still disconnected after Swarm was unavailable; nil when
// nothing is. A Swarm that works again does not reconnect the containers and the proxy by
// itself: SuspendSwarm sets this, and whoever repairs them reports with SetSwarmRepair.
func (d *Docker) SwarmRepair() error {
	if err := d.repair.Load(); err != nil {
		return *err
	}
	return nil
}

// SetSwarmRepair records what is still disconnected, nil when the repair is done.
func (d *Docker) SetSwarmRepair(err error) { d.repair.Store(&err) }

// SwarmError says why Swarm cannot be used; nil when it works or is not in use.
func (d *Docker) SwarmError() error { return d.cluster().err }

// serviceError keeps callers from acting on a service that only looks missing.
func (d *Docker) serviceError(err error) error {
	down := d.SwarmError()
	if err == nil || down == nil {
		return err
	}
	return fmt.Errorf("%w (%v)", down, err)
}

func (d *Docker) cluster() cluster {
	if c := d.swarm.Load(); c != nil {
		return *c
	}
	return cluster{}
}
func (d *Docker) Hybrid() bool { return d.cluster().hybrid }

type MigrationPlan struct {
	Containers        int    `json:"containers"`
	Resume            bool   `json:"resume"`
	Overlay           string `json:"overlay"`
	bridge, overlayID string
	targets           []string
}

// Bind retries to this installation's bridge. Never take over an unrelated cluster.
func (d *Docker) CheckMigration(ctx context.Context) (MigrationPlan, error) {
	p := MigrationPlan{Overlay: d.network + "-swarm"}
	if d.swarm.Load() != nil {
		return p, errors.New("Swarm already enabled")
	}
	b, err := d.cli.NetworkInspect(ctx, d.network, client.NetworkInspectOptions{})
	if err != nil || b.Network.Driver != "bridge" {
		return p, errors.New("expected the original Docker bridge")
	}
	p.bridge = b.Network.ID
	host, err := os.Hostname()
	if err != nil {
		return p, err
	}
	panel, err := d.cli.ContainerInspect(ctx, d.network, client.ContainerInspectOptions{})
	if err != nil || !strings.HasPrefix(panel.Container.ID, host) || panel.Container.NetworkSettings == nil || panel.Container.NetworkSettings.Networks[d.network] == nil {
		return p, errors.New("run migration from the installed panel on its original bridge")
	}
	p.targets = []string{panel.Container.ID}
	containers, err := d.ListContainers(ctx)
	if err != nil {
		return p, err
	}
	proxy := false
	for _, c := range containers {
		if c.Running && c.IP != "" {
			p.targets = append(p.targets, c.ID)
			if c.Kind == KindProxy {
				proxy = true
			}
		}
	}
	if !proxy {
		return p, errors.New("the managed proxy must be running")
	}
	p.Containers = len(p.targets)
	info, err := d.cli.Info(ctx, client.InfoOptions{})
	if err != nil {
		return p, err
	}
	key := d.prefix + ".bridge"
	switch info.Info.Swarm.LocalNodeState {
	case swarm.LocalNodeStateInactive:
	case swarm.LocalNodeStateActive:
		sw, err := d.cli.SwarmInspect(ctx, client.SwarmInspectOptions{})
		if err != nil || sw.Swarm.Spec.Labels[key] != p.bridge {
			return p, errors.New("Docker belongs to another Swarm")
		}
		p.Resume = true
	default:
		return p, errors.New("Docker Swarm is transitioning or unavailable")
	}
	n, err := d.cli.NetworkInspect(ctx, p.Overlay, client.NetworkInspectOptions{})
	if err == nil {
		if !p.Resume || n.Network.Labels[key] != p.bridge || n.Network.Driver != "overlay" || !n.Network.Attachable {
			return p, errors.New("conflicting overlay network")
		}
		p.overlayID = n.Network.ID
	} else if !errors.Is(wrapNotFound(err), ErrNotFound) {
		return p, err
	}
	return p, nil
}

func (d *Docker) Migrate(ctx context.Context, addr string, backup func() error, persist func(string) error) error {
	d.migration.Lock()
	defer d.migration.Unlock()
	p, err := d.CheckMigration(ctx)
	if err != nil {
		return err
	}
	ip, err := netip.ParseAddr(addr)
	if err != nil || !ip.Is4() || !ip.IsPrivate() {
		return errors.New("enter a private IPv4 address of this VPS")
	}
	if err := backup(); err != nil {
		return fmt.Errorf("snapshot: %w", err)
	}
	labels := map[string]string{d.prefix + ".bridge": p.bridge}
	if !p.Resume {
		_, err = d.cli.SwarmInit(ctx, client.SwarmInitOptions{AdvertiseAddr: addr, ListenAddr: addr + ":2377", Spec: swarm.Spec{Annotations: swarm.Annotations{Labels: labels}}})
		if err != nil {
			return fmt.Errorf("initialize manager: %w", err)
		}
	}
	if p.overlayID == "" {
		n, err := d.cli.NetworkCreate(ctx, p.Overlay, client.NetworkCreateOptions{Driver: "overlay", Attachable: true, Labels: labels})
		if err != nil {
			return fmt.Errorf("prepare overlay: %w", err)
		}
		p.overlayID = n.ID
	}
	return d.enableNetwork(ctx, p.Overlay, p.overlayID, func(id string) error {
		for _, target := range p.targets {
			if err := d.attach(ctx, target, id); err != nil {
				return err
			}
		}
		return persist(id)
	})
}

func (d *Docker) RestoreHybrid(ctx context.Context, id string) error {
	return d.enableNetwork(ctx, d.network+"-swarm", id, func(id string) error {
		return d.attach(ctx, d.network, id)
	})
}

// ReattachOverlay connects the containers that started while Swarm was unavailable to the
// overlay network. Call it after RestoreHybrid succeeds; it skips those already on it.
func (d *Docker) ReattachOverlay(ctx context.Context) error {
	d.migration.Lock()
	defer d.migration.Unlock()
	c := d.cluster()
	if !c.hybrid || c.err != nil {
		return nil
	}
	list, err := d.ListContainers(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, item := range list {
		if !item.Running || d.isService(item.ID) {
			continue
		}
		if err := d.attach(ctx, item.ID, c.network); err != nil && !errors.Is(wrapNotFound(err), ErrNotFound) {
			errs = append(errs, fmt.Errorf("%s: %w", item.Name, err))
		}
	}
	return errors.Join(errs...)
}

func (d *Docker) attach(ctx context.Context, id, overlay string) error {
	c, err := d.cli.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
	if err != nil {
		return err
	}
	if c.Container.NetworkSettings == nil {
		return errors.New("missing container networks")
	}
	nets := c.Container.NetworkSettings.Networks
	bridgeName, overlayName := d.network, d.network+"-swarm"
	// Platform services can have many private endpoints in addition to
	// their original infrastructure bridge.
	var observed Container
	kind := Kind("")
	if c.Container.Config != nil {
		observed.Labels = c.Container.Config.Labels
		kind = Kind(observed.Labels[d.labelKind()])
	}
	if kind == KindApp || kind == KindDatabase || (kind == "" && nets[d.network] == nil) {
		d.readProjectNetworks(&observed, nets)
	}
	if key := observed.ProjectNetwork; key != "" {
		bridgeName = d.projectName(key, false)
		// New hybrid containers already use only the project's overlay.
		if nets[bridgeName] == nil {
			if nets[d.projectName(key, true)] == nil {
				return errors.New("unexpected private project attachment")
			}
			return nil
		}
		net, err := d.ensureProject(ctx, key, true)
		if err != nil {
			return err
		}
		overlayName, overlay = net.name, net.id
	}
	bridge := nets[bridgeName]
	if bridge == nil {
		return nil
	}
	if ep := nets[overlayName]; ep != nil {
		if ep.NetworkID != overlay {
			return errors.New("unknown overlay attachment")
		}
		return nil
	}
	_, err = d.cli.NetworkConnect(ctx, overlay, client.NetworkConnectOptions{Container: c.Container.ID, EndpointConfig: &network.EndpointSettings{Aliases: bridge.Aliases, GwPriority: -1}})
	if err != nil {
		return fmt.Errorf("attach %s to overlay: %w", c.Container.Name, err)
	}
	return nil
}
