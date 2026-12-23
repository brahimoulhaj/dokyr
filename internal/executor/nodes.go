package executor

import (
	"context"
	"errors"
	"regexp"
	"sort"
	"strings"

	"github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/client"
)

type SwarmNode struct {
	ID           string  `json:"id"`
	Version      string  `json:"version"`
	Hostname     string  `json:"hostname"`
	Address      string  `json:"address"`
	Role         string  `json:"role"`
	State        string  `json:"state"`
	Availability string  `json:"availability"`
	CPUs         float64 `json:"cpus"`
	MemoryBytes  int64   `json:"memory_bytes"`
	Architecture string  `json:"architecture"`
	Engine       string  `json:"engine"`
}

func (d *Docker) SwarmNodes(ctx context.Context) ([]SwarmNode, error) {
	list, err := d.cli.NodeList(ctx, client.NodeListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]SwarmNode, 0, len(list.Items))
	for _, n := range list.Items {
		desc := n.Description
		out = append(out, SwarmNode{
			ID: n.ID, Version: n.Version.String(), Hostname: desc.Hostname, Address: n.Status.Addr,
			Role: string(n.Spec.Role), State: string(n.Status.State), Availability: string(n.Spec.Availability),
			CPUs: float64(desc.Resources.NanoCPUs) / 1e9, MemoryBytes: desc.Resources.MemoryBytes,
			Architecture: desc.Platform.Architecture, Engine: desc.Engine.EngineVersion,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Role != out[j].Role {
			return out[i].Role < out[j].Role
		}
		if out[i].Hostname != out[j].Hostname {
			return out[i].Hostname < out[j].Hostname
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

var ErrNodeChanged = errors.New("worker changed or unavailable")
var swarmNodeID = regexp.MustCompile("^[a-z0-9]{25}$")

func (d *Docker) SetWorkerAvailability(ctx context.Context, id, version, availability string) error {
	if !swarmNodeID.MatchString(id) || id == d.cluster().manager || d.cluster().manager == "" {
		return ErrNodeChanged
	}
	state := swarm.NodeAvailability(availability)
	switch state {
	case swarm.NodeAvailabilityActive, swarm.NodeAvailabilityPause, swarm.NodeAvailabilityDrain:
	default:
		return ErrNodeChanged
	}
	result, err := d.cli.NodeInspect(ctx, id, client.NodeInspectOptions{})
	if err != nil {
		return wrapNotFound(err)
	}
	n := result.Node
	if n.ID != id || n.Spec.Role != swarm.NodeRoleWorker || n.ManagerStatus != nil || n.Version.String() != version {
		return ErrNodeChanged
	}
	if n.Spec.Availability == state {
		return nil
	}
	n.Spec.Availability = state
	_, err = d.cli.NodeUpdate(ctx, id, client.NodeUpdateOptions{Version: n.Version, Spec: n.Spec})
	if err != nil && strings.Contains(err.Error(), "update out of sequence") {
		return ErrNodeChanged
	}
	return err
}
