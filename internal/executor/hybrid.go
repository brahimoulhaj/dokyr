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
		kind = Kind(c.Container.Config.Labels[d.labelKind()])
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
