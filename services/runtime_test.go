package services

import (
	"testing"

	"go.laravel.com/config"
)

func TestPanelSwarmReplicas(t *testing.T) {
	for _, tc := range []struct {
		name string
		vars map[string]string
		want int
	}{
		{"default", nil, 0},
		{"standalone", map[string]string{"DOKYR_SWARM": "false", "DOKYR_SWARM_REPLICAS": "2"}, 0},
		{"single replica", map[string]string{"DOKYR_SWARM": "true"}, 1},
		{"replicated", map[string]string{"DOKYR_SWARM": "true", "DOKYR_SWARM_REPLICAS": "2"}, 2},
		{"zero keeps swarm enabled", map[string]string{"DOKYR_SWARM": "true", "DOKYR_SWARM_REPLICAS": "0"}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := PanelConfig(config.NewEnv(tc.vars))
			if cfg.SwarmReplicas != tc.want {
				t.Fatalf("replicas = %d, want %d", cfg.SwarmReplicas, tc.want)
			}
		})
	}
}
