// SPDX-License-Identifier: Apache-2.0

package workspace

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

// fakeClaude writes a script named claude that records its arguments and
// hook secret in out.
func fakeClaude(t *testing.T, out string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "claude")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + shellQuote(out) + "\necho \"token=$TESSALY_HOOK_TOKEN socket=$TESSALY_HOOK_SOCKET\" >> " + shellQuote(out) + "\n"
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil { // #nosec G306 -- a test script must be executable.
		t.Fatal(err)
	}
	return path
}

func TestStartSetsUpHooksForClaudeCode(t *testing.T) {
	m, repo := setup(t)
	var ended atomic.Int32
	m.Hooks = &Hooks{
		Register: func(ws int64, agent string) (string, func()) { return "secret-" + agent, func() { ended.Add(1) } },
		Socket:   "/run/hooks.sock",
		Tess:     "/opt/my tools/tess",
	}
	out := filepath.Join(t.TempDir(), "out")
	ws := startAgent(t, m, repo, "hooked", fakeClaude(t, out), "fix it")
	waitExited(t, m, ws.ID)

	got, err := os.ReadFile(out) // #nosec G304 -- test file.
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(got)), "\n")
	settings := filepath.Join(m.home, "hooks", "workspace-"+strconv.FormatInt(ws.ID, 10)+".json")
	// The supervised permission mode adds its flags after the task.
	if len(lines) != 6 || lines[0] != "--settings" || lines[1] != settings || lines[2] != "fix it" ||
		lines[3] != "--permission-mode" || lines[4] != "default" {
		t.Fatalf("claude got %q, want --settings first, the task kept and the mode last", lines)
	}
	if lines[5] != "token=secret-test socket=/run/hooks.sock" {
		t.Errorf("env = %q", lines[5])
	}
	if ended.Load() != 1 {
		t.Errorf("secret ended %d times, want once when the agent exited", ended.Load())
	}

	info, err := os.Stat(settings)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("settings mode = %04o, want 0600", info.Mode().Perm())
	}
	raw, _ := os.ReadFile(settings) // #nosec G304 -- test file.
	var s struct {
		Hooks map[string][]struct {
			Hooks []struct{ Type, Command string }
		}
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	for _, event := range []string{"PostToolUse", "Stop"} {
		h := s.Hooks[event]
		if len(h) != 1 || h[0].Hooks[0].Command != `'/opt/my tools/tess' hook` {
			t.Errorf("%s hook = %+v", event, h)
		}
	}
	if strings.Contains(string(raw), "secret") {
		t.Error("the settings file holds the secret")
	}
}

func TestStartLeavesOtherAgentsAlone(t *testing.T) {
	m, repo := setup(t)
	m.Hooks = &Hooks{Register: func(int64, string) (string, func()) {
		t.Error("Register called for an agent without hooks")
		return "", func() {}
	}}
	out := filepath.Join(t.TempDir(), "out")
	ws := startAgent(t, m, repo, "plain", "sh", "-c", `printf '%s\n' "$@" > "$0"`, out)
	waitExited(t, m, ws.ID)
	if got, _ := os.ReadFile(out); strings.Contains(string(got), "--settings") { // #nosec G304 -- test file.
		t.Errorf("args = %q", got)
	}
}

func TestShellQuote(t *testing.T) {
	for in, want := range map[string]string{
		"/usr/bin/tess":   "'/usr/bin/tess'",
		"/a b/tess":       "'/a b/tess'",
		"/it's/$(x)/tess": `'/it'\''s/$(x)/tess'`,
	} {
		if got := shellQuote(in); got != want {
			t.Errorf("shellQuote(%q) = %q, want %q", in, got, want)
		}
	}
}
