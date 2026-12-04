// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"errors"
	"testing"

	"github.com/tessaly-dev/tessaly/internal/config"
)

func TestPresetsAreValidAgents(t *testing.T) {
	for _, p := range Presets {
		if err := config.CheckAgent(p.Name, config.Agent{Command: p.Command, Resume: p.Resume, Chat: p.Chat}); err != nil {
			t.Errorf("preset %s: %v", p.Name, err)
		}
		if p.Label == "" || p.Path != "" {
			t.Errorf("preset %s: label %q, path %q", p.Name, p.Label, p.Path)
		}
	}
}

func TestDetect(t *testing.T) {
	found := Detect(func(name string) (string, error) {
		if name == "claude-agent-acp" {
			return "/usr/local/bin/claude-agent-acp", nil
		}
		return "", errors.New("not found")
	})
	if len(found) != len(Presets) {
		t.Fatalf("Detect returned %d presets, want %d", len(found), len(Presets))
	}
	for _, p := range found {
		want := ""
		if p.Name == "claude" {
			want = "/usr/local/bin/claude-agent-acp"
		}
		if p.Path != want {
			t.Errorf("%s path = %q, want %q", p.Name, p.Path, want)
		}
	}
	if Presets[0].Path != "" {
		t.Error("Detect changed Presets")
	}
}
