package wireguard

import (
	"context"
	"os/exec"
	"strings"
	"testing"
)

const hubKey = "2du7/I/qg6BiFdc089V4xym66ZqI6H66IxxQ9p3wPHw="
const workerKey = "2du7/I/qg6BiFdc089V4xym66ZqI6H66IxxQ9p3wPH0="

func TestWorkerInput(t *testing.T) {
	run := Runner(func(context.Context, string) (string, error) { t.Fatal("invalid input reached host"); return "", nil })
	for _, addr := range []string{"127.0.0.1", "0.0.0.0", "::1", "192.168.231.3", "192.168.0.1;id", "192.168.0.1\nreboot", "224.0.0.1", "169.254.2.1"} {
		if _, _, err := run.Add(t.Context(), hubKey, workerKey, addr); err == nil {
			t.Fatal(addr)
		}
	}
	for _, key := range []string{hubKey, "", "$(id)", workerKey + "\n", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="} {
		if _, _, err := run.Add(t.Context(), hubKey, key, "192.168.252.15"); err == nil {
			t.Fatal(key)
		}
	}
}

func TestWorkerScripts(t *testing.T) {
	check := func(script string) {
		cmd := exec.Command("bash", "-n")
		cmd.Stdin = strings.NewReader(script)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	check(Prepare())
	run := Runner(func(_ context.Context, script string) (string, error) {
		check(script)
		if strings.Contains(script, "role=manager") {
			return "dokyr-key " + hubKey, nil
		}
		return "dokyr-address 192.168.231.2", nil
	})
	key, err := run.Manager(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	addr, cmd, err := run.Add(t.Context(), key, workerKey, "192.168.252.15")
	if err != nil || addr != "192.168.231.2" || !strings.Contains(cmd, "--data-path-addr") || !strings.Contains(cmd, "read -rs") {
		t.Fatal(addr, err)
	}
	check(cmd)
}
