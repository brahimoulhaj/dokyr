package executor

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/moby/moby/client"

	"panel/internal/brand"
)

const poolsFull = "all predefined address pools have been fully subnetted"

// fakeNetworks is a daemon whose own address ranges are used up: it creates a network only
// with a subnet, and refuses those in busy as taken without listing them.
func fakeNetworks(t *testing.T, listed []string, busy ...string) (*Docker, *[]string) {
	t.Helper()
	var asked []string
	fail := func(w http.ResponseWriter, code int, message string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(map[string]string{"message": message})
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Api-Version", "1.47")
		switch {
		case strings.HasSuffix(r.URL.Path, "/_ping"):
		case strings.HasSuffix(r.URL.Path, "/networks/create"):
			var in struct {
				IPAM *struct{ Config []struct{ Subnet string } }
			}
			_ = json.NewDecoder(r.Body).Decode(&in)
			subnet := ""
			if in.IPAM != nil && len(in.IPAM.Config) > 0 {
				subnet = in.IPAM.Config[0].Subnet
			}
			asked = append(asked, subnet)
			switch {
			case subnet == "":
				fail(w, http.StatusInternalServerError, poolsFull)
			case slices.Contains(busy, subnet):
				fail(w, http.StatusForbidden, "invalid pool request: Pool overlaps with other one on this address space")
			default:
				w.WriteHeader(http.StatusCreated)
				_, _ = w.Write([]byte(`{"Id":"net1"}`))
			}
		case strings.HasSuffix(r.URL.Path, "/networks"):
			var out []map[string]any
			for _, s := range listed {
				out = append(out, map[string]any{"Name": s, "IPAM": map[string]any{"Config": []map[string]string{{"Subnet": s}}}})
			}
			_ = json.NewEncoder(w).Encode(out)
		default:
			fail(w, http.StatusNotFound, "not found")
		}
	}))
	t.Cleanup(srv.Close)
	d, err := NewDocker(Options{Host: "tcp://" + strings.TrimPrefix(srv.URL, "http://"), Network: "n", LabelPrefix: "p"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d, &asked
}

func TestBridgeGetsASubnetWhenDockerHasNone(t *testing.T) {
	proc := t.TempDir()
	if err := os.MkdirAll(filepath.Join(proc, "1/net"), 0o755); err != nil {
		t.Fatal(err)
	}
	// The server's private network is 10.212.1.0/24.
	routes := "Iface\tDestination\tGateway\tFlags\tRefCnt\tUse\tMetric\tMask\tMTU\tWindow\tIRTT\n" +
		"eth0\t00000000\t0101A8C0\t0003\t0\t0\t0\t00000000\t0\t0\t0\n" +
		"eth1\t0001D40A\t00000000\t0001\t0\t0\t0\t00FFFFFF\t0\t0\t0\n"
	if err := os.WriteFile(filepath.Join(proc, "1/net/route"), []byte(routes), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv(brand.EnvPrefix()+"HOST_PROC", proc)

	d, asked := fakeNetworks(t, []string{"172.17.0.0/16", "10.212.0.0/24"}, "10.212.2.0/24")
	id, err := d.createBridge(t.Context(), "app", client.NetworkCreateOptions{Driver: "bridge"})
	if err != nil || id != "net1" {
		t.Fatalf("createBridge = %q, %v", id, err)
	}
	// Docker chooses first; then the first range neither a network nor the host uses, and
	// the one after it when Docker says that one is taken.
	if want := []string{"", "10.212.2.0/24", "10.212.3.0/24"}; !slices.Equal(*asked, want) {
		t.Errorf("asked for %q, want %q", *asked, want)
	}

	d, _ = fakeNetworks(t, []string{spareSubnets.String()})
	if _, err := d.createBridge(t.Context(), "app", client.NetworkCreateOptions{Driver: "bridge"}); err == nil || !strings.Contains(err.Error(), poolsFull) {
		t.Errorf("nothing left: %v", err)
	}
}

func TestParseRoutes(t *testing.T) {
	got := parseRoutes("Iface\tDestination\tGateway\tFlags\tRefCnt\tUse\tMetric\tMask\tMTU\tWindow\tIRTT\n" +
		"eth0\t00000000\t0101A8C0\t0003\t0\t0\t0\t00000000\t0\t0\t0\n" + // default
		"wg0\t0000000A\t00000000\t0001\t0\t0\t0\t000000FF\t0\t0\t0\n" + // 10.0.0.0/8: wider than the range
		"eth1\t0000D50A\t00000000\t0001\t0\t0\t0\t0000FFFF\t0\t0\t0\n" + // 10.213.0.0/16
		"eth2\t0501D40A\t00000000\t0005\t0\t0\t0\tFFFFFFFF\t0\t0\t0\n" + // 10.212.1.5/32
		"broken\n")
	want := []netip.Prefix{netip.MustParsePrefix("10.213.0.0/16"), netip.MustParsePrefix("10.212.1.5/32")}
	if !slices.Equal(got, want) {
		t.Errorf("parseRoutes = %v, want %v", got, want)
	}
	for s := range freeSubnets(spareSubnets, spareSubnetBits, append(got, netip.MustParsePrefix("10.212.0.0/16"))) {
		if s.String() != "10.214.0.0/24" {
			t.Errorf("first free = %s, want 10.214.0.0/24", s)
		}
		break
	}
}
