package executor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/moby/moby/client"
	"golang.org/x/crypto/ssh"
)

// Worker access is deliberately independent of scheduler membership. Only
// operators with access to the manager filesystem can trust a new SSH host.
type Workers struct {
	Manager *Docker
	Dir     string
	mu      sync.Mutex
	clients map[string]*Docker
}

func (w *Workers) Close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, d := range w.clients {
		d.Close()
	}
}

func (w *Workers) Host(ctx context.Context, id string) (*Docker, error) {
	if w == nil || !swarmNodeID.MatchString(id) || w.Manager.cluster().manager == "" {
		return nil, ErrNodeChanged
	}
	n, err := w.Manager.cli.NodeInspect(ctx, id, client.NodeInspectOptions{})
	if err != nil || n.Node.ID != id || n.Node.Spec.Role != "worker" || n.Node.Status.State != "ready" {
		return nil, ErrNodeChanged
	}
	addr := net.JoinHostPort(n.Node.Status.Addr, "22")
	w.mu.Lock()
	if w.clients == nil {
		w.clients = make(map[string]*Docker)
	}
	d := w.clients[id]
	if d == nil || d.workerAddr != addr {
		dir := filepath.Join(w.Dir, id)
		cli, err := client.New(client.WithDialContext(func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialWorker(ctx, dir, addr)
		}))
		if err != nil {
			w.mu.Unlock()
			return nil, err
		}
		if d != nil {
			d.Close()
		}
		name := w.Manager.Network()
		if w.Manager.Hybrid() {
			name += "-swarm"
		}
		d = &Docker{manager: w.Manager, cli: cli, network: name, prefix: w.Manager.prefix, workerAddr: addr}
		w.clients[id] = d
	}
	w.mu.Unlock()
	info, err := d.cli.Info(ctx, client.InfoOptions{})
	if err != nil {
		return nil, fmt.Errorf("worker Docker over SSH: %w", err)
	}
	if info.Info.Swarm.NodeID != id || info.Info.Swarm.LocalNodeState != "active" {
		return nil, ErrNodeChanged
	}
	return d, nil
}

type workerConn struct {
	net.Conn
	in  io.WriteCloser
	out io.Reader
}

func (c *workerConn) Read(b []byte) (int, error)  { return c.out.Read(b) }
func (c *workerConn) Write(b []byte) (int, error) { return c.in.Write(b) }
func (c *workerConn) CloseWrite() error           { return c.in.Close() }

func dialWorker(ctx context.Context, dir, addr string) (net.Conn, error) {
	key, err := os.ReadFile(filepath.Join(dir, "key"))
	if err != nil {
		return nil, errors.New("configure a dedicated worker SSH key on the manager")
	}
	signer, err := ssh.ParsePrivateKey(key)
	if err != nil {
		return nil, errors.New("invalid worker SSH identity")
	}
	host, err := os.ReadFile(filepath.Join(dir, "host.pub"))
	if err != nil {
		return nil, err
	}
	pub, _, _, _, err := ssh.ParseAuthorizedKey(host)
	if err != nil {
		return nil, errors.New("invalid worker SSH host key")
	}
	user, err := os.ReadFile(filepath.Join(dir, "user"))
	if err != nil {
		return nil, err
	}
	dialer := net.Dialer{Timeout: 5 * time.Second}
	raw, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			raw.Close()
		}
	}()
	_ = raw.SetDeadline(time.Now().Add(10 * time.Second))
	conn, chans, requests, err := ssh.NewClientConn(raw, addr, &ssh.ClientConfig{User: strings.TrimSpace(string(user)), Auth: []ssh.AuthMethod{ssh.PublicKeys(signer)}, HostKeyAlgorithms: []string{pub.Type()}, HostKeyCallback: ssh.FixedHostKey(pub)})
	if err != nil {
		return nil, err
	}
	c := ssh.NewClient(conn, chans, requests)
	session, err := c.NewSession()
	if err != nil {
		return nil, err
	}
	in, err := session.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := session.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := session.Start("docker system dial-stdio"); err != nil {
		return nil, err
	}
	_ = raw.SetDeadline(time.Time{})
	ok = true
	return &workerConn{Conn: raw, in: in, out: out}, nil
}

// A missing or foreign volume is never adopted on a subsequent deployment.
func (d *Docker) CheckVolume(ctx context.Context, name, owner string, create bool) error {
	result, err := d.cli.VolumeInspect(ctx, name, client.VolumeInspectOptions{})
	if errors.Is(wrapNotFound(err), ErrNotFound) && create {
		v, err := d.cli.VolumeCreate(ctx, client.VolumeCreateOptions{Name: name, Driver: "local", Labels: map[string]string{d.labelResource(): owner}})
		if err != nil {
			return err
		}
		result.Volume = v.Volume
	} else if err != nil {
		return err
	}
	if result.Volume.Driver != "local" || result.Volume.Labels[d.labelResource()] != owner {
		return errors.New("worker volume belongs to a different workload")
	}
	return nil
}

// VerifyDatabaseVolume never creates missing storage during a runtime change.
func (d *Docker) VerifyDatabaseVolume(ctx context.Context, name string, swarm bool) error {
	if swarm && d.cluster().manager == "" {
		return errors.New("Swarm is unavailable on this host")
	}
	v, err := d.cli.VolumeInspect(ctx, name, client.VolumeInspectOptions{})
	if err != nil || v.Volume.Driver != "local" || v.Volume.Name != name {
		return errors.New("the original database volume is unavailable")
	}
	return nil
}
