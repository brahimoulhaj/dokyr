// Package powerdns manages the optional authoritative server on the panel network.
package powerdns

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"app/internal/executor"
)

const Image = "powerdns/pdns-auth-50:latest"
const Resource = "powerdns"

type Status struct {
	Local     bool       `json:"local,omitempty"`
	Operation *Operation `json:"operation,omitempty"`
	Enabled   bool       `json:"enabled"` // API ready for zone management
	Running   bool       `json:"running"`
	Step      string     `json:"step,omitempty"`
	Error     string     `json:"error,omitempty"`
}

type Server struct {
	op                 Operation
	lines              []LogLine
	ex                 executor.Executor
	name, keyPath, url string
	local              bool
	mu                 sync.Mutex
	step, failure      string
	stopFailed         bool
	edits              sync.Mutex
}

func New(ex executor.Executor, name, keyPath string) *Server {
	return &Server{ex: ex, name: name, keyPath: keyPath}
}

// NewLocal keeps native development separate from the production container,
// volume and DNS ports. Docker Desktop cannot route to a container IP.
func NewLocal(ex executor.Executor, name, keyPath string) *Server {
	s := New(ex, name+"-local", keyPath)
	s.local = true
	s.url = "http://127.0.0.1:18083/api/v1/servers/localhost/zones"
	return s
}

func (s *Server) inspect(ctx context.Context) (executor.Container, error) {
	c, err := s.ex.InspectContainer(ctx, s.name)
	if errors.Is(err, executor.ErrNotFound) {
		return executor.Container{}, nil
	}
	if err == nil && (c.Kind != executor.KindService || c.ResourceID != Resource) {
		return executor.Container{}, errors.New("PowerDNS container name is already in use")
	}
	return c, err
}

func (s *Server) Status(ctx context.Context) Status {
	s.mu.Lock()
	stopFailed := s.stopFailed
	st := s.snapshotLocked()
	s.mu.Unlock()
	if st.Step != "" {
		return st
	}
	c, err := s.inspect(ctx)
	if err != nil {
		st.Error = err.Error()
	} else if c.Running {
		st.Running = true
		if _, err := s.Zones(ctx); err != nil {
			st.Error = err.Error()
		} else {
			st.Enabled = true
			if !stopFailed {
				st.Error = ""
			}
		}
	}
	return st
}

// Start returns immediately. Only one lifecycle change may run at a time.
func (s *Server) Start(enable bool, addresses ...string) (Status, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.step != "" {
		return Status{}, false
	}
	s.step = "Stopping PowerDNS"
	if enable {
		s.step = "Preparing PowerDNS"
	}
	s.failure = ""
	s.op = Operation{ID: rand.Text(), Enable: enable, StartedAt: time.Now().UTC()}
	s.lines = nil
	s.appendLocked(s.step)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		err := s.apply(ctx, enable, addresses...)
		s.mu.Lock()
		defer s.mu.Unlock()
		now := time.Now().UTC()
		s.op.FinishedAt = &now
		s.step = ""
		s.stopFailed = !enable && err != nil
		if err != nil {
			s.failure = err.Error()
			s.op.Error = s.failure
			s.appendLocked("Failed: " + s.failure)
		} else if enable {
			s.appendLocked("PowerDNS is ready")
		} else {
			s.appendLocked("PowerDNS stopped")
		}
	}()
	return s.snapshotLocked(), true
}

func (s *Server) apply(ctx context.Context, enable bool, addresses ...string) error {
	s.edits.Lock()
	defer s.edits.Unlock()
	c, err := s.inspect(ctx)
	if err != nil {
		return err
	}
	if !enable {
		if c.ID != "" {
			return s.ex.RemoveContainer(ctx, c.ID, true)
		}
		return nil
	}
	if c.Running {
		return s.waitReady(ctx)
	}
	s.progress("Pulling " + Image)
	if err = s.ex.PullImage(ctx, Image, nil, s.pullProgress); err != nil {
		return err
	}
	s.progress("Preparing the PowerDNS container")
	if c.ID != "" {
		if err = s.ex.RemoveContainer(ctx, c.ID, true); err != nil {
			return err
		}
	}
	key := rand.Text() + rand.Text()
	if err = os.WriteFile(s.keyPath, []byte(key), 0600); err != nil {
		return err
	}
	// Wildcard bindings overlap the host resolver on 127.0.0.53. Keep
	// wildcard publication only for hosts behind NAT with no public address.
	if len(addresses) == 0 {
		addresses = []string{""}
	}
	var ports []executor.PortBinding
	port := 53
	if s.local {
		port = 1053
		addresses = []string{"127.0.0.1"}
		ports = append(ports, executor.PortBinding{HostIP: "127.0.0.1", HostPort: 18083, ContainerPort: 8081, Protocol: "tcp"})
	}
	for _, address := range addresses {
		for _, protocol := range []string{"tcp", "udp"} {
			ports = append(ports, executor.PortBinding{HostIP: address, HostPort: port, ContainerPort: 53, Protocol: protocol})
		}
	}
	s.progress(fmt.Sprintf("Publishing TCP and UDP port %d on %s", port, strings.Join(addresses, ", ")))
	id, err := s.ex.CreateContainer(ctx, executor.ContainerSpec{
		Name: s.name, Image: Image, Kind: executor.KindService, ResourceID: Resource,
		Env:     map[string]string{"PDNS_AUTH_API_KEY": key},
		Ports:   ports,
		Mounts:  []executor.Mount{{Volume: s.name + "-data", Target: "/var/lib/powerdns"}},
		Restart: executor.RestartUnlessStopped,
	})
	if err != nil {
		return err
	}
	s.progress("Starting PowerDNS")
	if err = s.ex.StartContainer(ctx, id); err != nil {
		return err
	}
	return s.waitReady(ctx)
}

func (s *Server) waitReady(ctx context.Context) error {
	s.progress("Checking the PowerDNS API")
	ready, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	for {
		if _, err := s.Zones(ready); err == nil {
			return nil
		}
		select {
		case <-ready.Done():
			return fmt.Errorf("PowerDNS API did not become ready: %w", ready.Err())
		case <-time.After(time.Second):
		}
	}
}

var client = &http.Client{Transport: &http.Transport{}, Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (s *Server) request(ctx context.Context, method, path string, in, out any) error {
	key, err := os.ReadFile(s.keyPath)
	if err != nil {
		return err
	}
	var body bytes.Buffer
	if in != nil {
		if err = json.NewEncoder(&body).Encode(in); err != nil {
			return err
		}
	}
	// Use the managed container IP. An app can claim an alias on the shared network.
	base := s.url
	if base == "" {
		c, err := s.inspect(ctx)
		if err != nil {
			return err
		}
		if !c.Running || c.IP == "" {
			return errors.New("PowerDNS is not connected to the panel network")
		}
		base = "http://" + net.JoinHostPort(c.IP, "8081") + "/api/v1/servers/localhost/zones"
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, &body)
	if err != nil {
		return err
	}
	req.Header.Set("X-API-Key", string(key))
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		var result struct{ Error string }
		_ = json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&result)
		return fmt.Errorf("PowerDNS %s: %s", resp.Status, result.Error)
	}
	if out != nil {
		return json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(out)
	}
	return nil
}

func (s *Server) Zones(ctx context.Context) ([]string, error) {
	var zones []struct{ Name string }
	if err := s.request(ctx, "GET", "", nil, &zones); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(zones))
	for _, z := range zones {
		names = append(names, strings.TrimSuffix(z.Name, "."))
	}
	return names, nil
}
