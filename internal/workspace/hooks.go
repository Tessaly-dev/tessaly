// SPDX-License-Identifier: Apache-2.0

package workspace

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/tessaly-dev/tessaly/internal/hooks"
	"github.com/tessaly-dev/tessaly/internal/store"
)

// Hooks is how an agent run gets to report its own tool calls and turns.
type Hooks struct {
	// Register makes a secret for one run and a function that ends it.
	Register func(ws int64, agent string) (token string, done func())
	// Socket is the hook socket path.
	Socket string
	// Tess is the absolute path of the tess binary, which the hooks run.
	Tess string
}

// supportsHooks reports whether program is Claude Code, the agent whose
// hooks Tessaly knows.
func supportsHooks(program string) bool { return filepath.Base(program) == "claude" }

// withHooks sets up hooks for a run of agent in ws when the agent supports
// them: it writes a settings file that runs "tess hook" after each tool
// call and at the end of each turn, adds --settings with that file to argv,
// and puts the run's secret in env. It returns a function that ends the
// secret, which is safe to call when no hooks were set up.
func (m *Manager) withHooks(ws store.Workspace, agent string, argv, env []string) ([]string, []string, func(), error) {
	h := m.Hooks
	if h == nil || len(argv) == 0 || !supportsHooks(argv[0]) {
		return argv, env, func() {}, nil
	}
	path := filepath.Join(m.home, "hooks", "workspace-"+strconv.FormatInt(ws.ID, 10)+".json")
	if err := writeHookSettings(path, h.Tess); err != nil {
		return nil, nil, nil, err
	}
	token, done := h.Register(ws.ID, agent)
	out := append([]string{argv[0], "--settings", path}, argv[1:]...)
	env = append(env, hooks.EnvToken+"="+token, hooks.EnvSocket+"="+h.Socket)
	return out, env, done, nil
}

// writeHookSettings writes the Claude Code settings that run tess hook.
// The file holds no secret: the run's secret travels in the environment.
func writeHookSettings(path, tess string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create hooks folder: %w", err)
	}
	cmd := []map[string]string{{"type": "command", "command": shellQuote(tess) + " hook"}}
	settings := map[string]any{"hooks": map[string]any{
		"PostToolUse": []map[string]any{{"matcher": "*", "hooks": cmd}},
		"Stop":        []map[string]any{{"hooks": cmd}},
	}}
	b, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC|syscall.O_NOFOLLOW, 0o600) // #nosec G304 -- path is built from the workspace id.
	if err != nil {
		return fmt.Errorf("write hook settings: %w", err)
	}
	if _, err := f.Write(b); err != nil {
		_ = f.Close()
		return fmt.Errorf("write hook settings: %w", err)
	}
	return f.Close()
}

// shellQuote quotes s for a POSIX shell, which Claude Code runs hook
// commands with.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
