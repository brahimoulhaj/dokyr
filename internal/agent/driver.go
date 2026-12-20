// Package agent manages persistent, isolated AI agent workloads (Hermes, OpenClaw, etc.)
// through the executor seam, separate from application projects.
package agent

import (
	"context"
	"fmt"
	"slices"

	"panel/internal/executor"
	"panel/internal/store"
)

// Engine describes a supported AI agent runtime shown in the panel catalog.
type Engine struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Description     string   `json:"description"`
	Versions        []string `json:"versions"`
	Available       bool     `json:"available"`
	Providers       []string `json:"providers"`
	Channels        []string `json:"channels"`
	DefaultCPU      float64  `json:"default_cpu"`
	DefaultMemoryMB int64    `json:"default_memory_mb"`
}

// Engines returns the catalog of agent runtimes. Hermes is available first;
// OpenClaw is listed as upcoming so the UI reflects the multi-engine design.
func Engines() []Engine {
	return []Engine{
		{
			ID:              "hermes",
			Name:            "Hermes Agent",
			Description:     "Self-improving autonomous agent by Nous Research with persistent memory, skills, cron schedules, and multi-channel messaging.",
			Versions:        []string{"latest"},
			Available:       true,
			Providers:       []string{"openrouter", "anthropic", "openai", "gemini", "custom"},
			Channels:        []string{"telegram", "discord", "slack"},
			DefaultCPU:      2,
			DefaultMemoryMB: 2048,
		},
		{
			ID:              "openclaw",
			Name:            "OpenClaw",
			Description:     "Multi-channel personal assistant gateway with WhatsApp, Telegram, Discord, and ClawHub skills.",
			Versions:        []string{"latest"},
			Available:       false,
			Providers:       []string{"openrouter", "anthropic", "openai", "gemini"},
			Channels:        []string{"telegram", "whatsapp", "discord", "slack"},
			DefaultCPU:      2,
			DefaultMemoryMB: 2048,
		},
	}
}

// Driver translates an AgentInstance and its decrypted secrets into a container spec
// and syncs any engine-specific configuration files into its persistent volume.
type Driver interface {
	Spec(a store.AgentInstance, secrets map[string]string, proxyBaseURL string) executor.ContainerSpec
	SyncFiles(ctx context.Context, ex executor.CommandExecutor, cid string, a store.AgentInstance, secrets map[string]string, proxyBaseURL string) error
}

func engineDriver(engine, version string) (Driver, error) {
	for _, e := range Engines() {
		if e.ID == engine {
			if !e.Available {
				return nil, fmt.Errorf("%w: engine %s is not available yet", ErrInvalid, e.Name)
			}
			if !slices.Contains(e.Versions, version) {
				return nil, fmt.Errorf("%w: unsupported version %q for %s", ErrInvalid, version, e.Name)
			}
			switch engine {
			case "hermes":
				return hermes{}, nil
			}
		}
	}
	return nil, fmt.Errorf("%w: choose a supported agent engine and version", ErrInvalid)
}
