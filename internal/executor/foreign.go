package executor

import (
	"context"
	"fmt"
	"strings"

	"github.com/moby/moby/client"
)

// ServiceContainer returns the running container on this server of a Swarm service that
// another platform manages. The panel's own workloads are never returned: the caller names
// the service, and must not reach a database of another project that way.
func (d *Docker) ServiceContainer(ctx context.Context, service string) (string, error) {
	notFound := fmt.Errorf("service %s: %w", service, ErrNotFound)
	// The panel's own services are told by their names: their containers carry no labels of it.
	if service == "" || strings.HasPrefix(service, "swarm-app-") || strings.HasPrefix(service, "swarm-db-") || strings.HasPrefix(service, d.prefix+"-") {
		return "", notFound
	}
	res, err := d.cli.ContainerList(ctx, client.ContainerListOptions{
		Filters: make(client.Filters).Add("label", "com.docker.swarm.service.name="+service).Add("status", "running"),
	})
	if err != nil {
		return "", fmt.Errorf("list containers of service %s: %w", service, err)
	}
	for _, c := range res.Items {
		if c.Labels[d.labelManaged()] != "true" {
			return c.ID, nil
		}
	}
	return "", notFound
}
