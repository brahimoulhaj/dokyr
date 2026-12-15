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

	"panel/internal/executor"
)

const Image = "powerdns/pdns-auth-50:latest"
const Resource = "powerdns"

type Status struct {
	Enabled bool   `json:"enabled"` // API ready for zone management
	Running bool   `json:"running"`
	Step    string `json:"step,omitempty"`
	Error   string `json:"error,omitempty"`
}

type Server struct {
	ex                 executor.Executor
	name, keyPath, url string
	mu                 sync.Mutex
	step, failure      string
	stopFailed         bool
	edits              sync.Mutex
}

func New(ex executor.Executor, name, keyPath string) *Server {
	return &Server{ex: ex, name: name, keyPath: keyPath}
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
	st := Status{Step: s.step, Error: s.failure}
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
func (s *Server) Start(enable bool) (Status, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.step != "" {
		return Status{}, false
	}
	s.step = "Stopping PowerDNS"
	if enable {
		s.step = "Pulling " + Image
	}
	s.failure = ""
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		err := s.apply(ctx, enable)
		s.mu.Lock()
		defer s.mu.Unlock()
		s.step = ""
		s.stopFailed = !enable && err != nil
		if err != nil {
			s.failure = err.Error()
		}
	}()
	return Status{Step: s.step}, true
}

func (s *Server) apply(ctx context.Context, enable bool) error {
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
	if err = s.ex.PullImage(ctx, Image, nil, nil); err != nil {
		return err
	}
	s.mu.Lock()
	s.step = "Starting PowerDNS"
	s.mu.Unlock()
	if c.ID != "" {
		if err = s.ex.RemoveContainer(ctx, c.ID, true); err != nil {
			return err
		}
	}
	key := rand.Text() + rand.Text()
	if err = os.WriteFile(s.keyPath, []byte(key), 0600); err != nil {
		return err
	}
	id, err := s.ex.CreateContainer(ctx, executor.ContainerSpec{
		Name: s.name, Image: Image, Kind: executor.KindService, ResourceID: Resource,
		Env:     map[string]string{"PDNS_AUTH_API_KEY": key},
		Ports:   []executor.PortBinding{{HostPort: 53, ContainerPort: 53, Protocol: "tcp"}, {HostPort: 53, ContainerPort: 53, Protocol: "udp"}},
		Mounts:  []executor.Mount{{Volume: s.name + "-data", Target: "/var/lib/powerdns"}},
		Restart: executor.RestartUnlessStopped,
	})
	if err != nil {
		return err
	}
	if err = s.ex.StartContainer(ctx, id); err != nil {
		return err
	}
	return s.waitReady(ctx)
}

func (s *Server) waitReady(ctx context.Context) error {
	s.mu.Lock()
	s.step = "Checking the PowerDNS API"
	s.mu.Unlock()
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
