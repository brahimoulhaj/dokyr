package executor

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestServiceContainer(t *testing.T) {
	d := newTestDocker(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	run := func(service string, labels ...string) string {
		t.Helper()
		args := []string{"run", "-d", "--rm", "--label", "com.docker.swarm.service.name=" + service}
		for _, l := range labels {
			args = append(args, "--label", l)
		}
		out, err := exec.CommandContext(ctx, "docker", append(args, "alpine:3.22", "sleep", "60")...).Output()
		if err != nil {
			t.Fatalf("start %s: %v", service, err)
		}
		id := strings.TrimSpace(string(out))
		t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", id).Run() })
		return id
	}
	foreign, own, swarm := d.prefix+"x-shop", d.prefix+"x-own", "swarm-db-"+d.prefix
	want := run(foreign)
	run(own, d.labelManaged()+"=true")
	run(swarm)
	if got, err := d.ServiceContainer(ctx, foreign); err != nil || got != want {
		t.Errorf("another platform's service = %q, %v; want %q", got, err, want)
	}
	for _, name := range []string{"", own, swarm, d.prefix + "x-missing"} {
		if got, err := d.ServiceContainer(ctx, name); !errors.Is(err, ErrNotFound) {
			t.Errorf("%q = %q, %v; want ErrNotFound", name, got, err)
		}
	}
}
