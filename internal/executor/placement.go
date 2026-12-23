package executor

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/distribution/reference"
	"github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/client"
)

// A spread service has at most one task per host. Never silently relax a pin
// when a worker is removed, paused or unavailable.
func Placement(nodes []SwarmNode, target string, replicas int) (*swarm.Placement, error) {
	ready := 0
	for _, n := range nodes {
		if n.State != "ready" || n.Availability != "active" {
			continue
		}
		ready++
		if n.Role == "worker" && swarmNodeID.MatchString(n.ID) && target == "worker:"+n.ID {
			return &swarm.Placement{Constraints: []string{"node.id==" + n.ID}}, nil
		}
	}
	if target == "spread" && replicas >= 2 && ready >= replicas {
		return &swarm.Placement{MaxReplicas: 1}, nil
	}
	return nil, ErrNodeChanged
}

// Use the digest from the manager's successful pull. A mutable tag could
// otherwise resolve differently on each worker.
func pinnedImage(image string, digests []string) (string, error) {
	ref, err := reference.ParseNormalizedNamed(image)
	if err != nil {
		return "", err
	}
	if _, ok := ref.(reference.Digested); ok {
		return image, nil
	}
	for _, digest := range digests {
		named, err := reference.ParseNormalizedNamed(digest)
		if err != nil || named.Name() != ref.Name() {
			continue
		}
		if _, ok := named.(reference.Digested); ok {
			return named.String(), nil
		}
	}
	return "", errors.New("worker placement requires an image pulled from a registry")
}

func (d *Docker) remoteSpec(ctx context.Context, s ContainerSpec) (*swarm.Placement, string, string, error) {
	nodes, err := d.SwarmNodes(ctx)
	if err != nil {
		return nil, "", "", err
	}
	placement, err := Placement(nodes, s.Placement, s.Replicas)
	if err != nil {
		return nil, "", "", fmt.Errorf("not enough ready active nodes for %s: %w", s.Placement, err)
	}
	result, err := d.cli.ImageInspect(ctx, s.Image)
	if err != nil {
		return nil, "", "", err
	}
	image, err := pinnedImage(s.Image, result.RepoDigests)
	if err != nil {
		return nil, "", "", err
	}
	var auth string
	if s.PullAuth != nil {
		auth, err = encodeAuth(*s.PullAuth)
	}
	return placement, image, auth, err
}

type ServicePlacement struct {
	Running []string
	Desired []string
}

// Match the live deployment by service name, independently of the saved
// preference for the next deployment.
func (d *Docker) ServiceHosts(ctx context.Context) (map[string]ServicePlacement, error) {
	services, err := d.cli.ServiceList(ctx, client.ServiceListOptions{Filters: make(client.Filters).Add("label", d.labelManaged()+"=true")})
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, s := range services.Items {
		if strings.HasPrefix(s.Spec.Name, "swarm-app-") && s.Spec.Labels[d.labelKind()] == string(KindApp) {
			names[s.ID] = s.Spec.Name
		}
	}
	out := map[string]ServicePlacement{}
	if len(names) == 0 {
		return out, nil
	}
	tasks, err := d.cli.TaskList(ctx, client.TaskListOptions{Filters: make(client.Filters).Add("desired-state", "running")})
	if err != nil {
		return nil, err
	}
	for _, t := range tasks.Items {
		if name := names[t.ServiceID]; name != "" && t.DesiredState == swarm.TaskStateRunning {
			p := out[name]
			p.Desired = append(p.Desired, t.NodeID)
			if t.Status.State == swarm.TaskStateRunning && t.NodeID != "" {
				p.Running = append(p.Running, t.NodeID)
			}
			out[name] = p
		}
	}
	return out, nil
}
