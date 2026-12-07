// SPDX-License-Identifier: Apache-2.0

package workspace

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/tessaly-dev/tessaly/internal/events"
	"github.com/tessaly-dev/tessaly/internal/ptyx"
	"github.com/tessaly-dev/tessaly/internal/scripts"
	"github.com/tessaly-dev/tessaly/internal/store"
)

// A workspace runs one script at a time, apart from its agent. Scripts come
// from the repo's .tessaly/scripts.toml and run only while you trust that
// file's exact content. See package scripts.

// ErrUntrusted means the repo's scripts file changed since you last
// trusted it, or you never did.
var ErrUntrusted = errors.New("review and trust this repository's scripts first")

// ErrNoScript means the workspace runs no script.
var ErrNoScript = errors.New("no script is running in this workspace")

// ErrScriptRunning means the workspace runs a script already.
var ErrScriptRunning = errors.New("a script is running already. Stop it first")

// ErrUnknownScript means the scripts file has no script of that name.
var ErrUnknownScript = errors.New("this repository has no such script")

// ScriptStatus is the last script run of a workspace.
type ScriptStatus struct {
	Name     string `json:"name"`
	Running  bool   `json:"running"`
	ExitCode *int   `json:"exitCode,omitempty"`
	// Queued names the agent that starts once setup ends well.
	Queued string `json:"queued,omitempty"`
}

// scriptRun is one script process. Fields other than proc and done are
// guarded by Manager.runMu.
type scriptRun struct {
	name    string
	proc    *ptyx.Process
	done    chan struct{}
	running bool
	code    *int
	// queued starts the agent that asked to start while setup ran.
	queued      func()
	queuedAgent string
}

// LoadScripts returns repo's scripts file and whether you trust it.
func (m *Manager) LoadScripts(ctx context.Context, repo store.Repo) (scripts.File, bool, error) {
	f, err := scripts.Read(repo.Path)
	if err != nil {
		return f, false, err
	}
	hash, err := m.store.ScriptsTrusted(ctx, repo.ID)
	if err != nil {
		return f, false, err
	}
	return f, hash == f.Hash, nil
}

// ErrForkSetup says why setup did not run in a workspace made from a fork.
var ErrForkSetup = errors.New("this code comes from a fork, so review it first, then run setup from the Scripts tab")

// autoSetup runs the setup script in a new workspace when the repo has one
// you trust. Problems go to the activity log: the workspace is made either
// way. Code from a fork is written by someone outside the repo, and setup
// often runs its code (such as install scripts), so it never runs there on
// its own.
func (m *Manager) autoSetup(ctx context.Context, repo store.Repo, ws store.Workspace, fork bool) {
	f, trusted, err := m.LoadScripts(ctx, repo)
	if errors.Is(err, scripts.ErrNone) || (err == nil && (!trusted || f.Setup == "")) {
		return
	}
	if err == nil && fork {
		err = ErrForkSetup
	} else if err == nil {
		err = m.RunScript(ctx, repo, ws, "setup")
	}
	if err != nil {
		m.Events.Emit(ctx, events.Event{Workspace: ws.ID, Kind: events.ScriptExited,
			Summary: "Setup did not run: " + err.Error(), Data: map[string]string{"script": "setup"}})
	}
}

// RunScript runs the script called name in ws, if you trust the repo's
// scripts file as it is now.
func (m *Manager) RunScript(ctx context.Context, repo store.Repo, ws store.Workspace, name string) error {
	if !slices.Contains(scripts.Names, name) {
		return ErrUnknownScript
	}
	f, trusted, err := m.LoadScripts(ctx, repo)
	if err != nil {
		return err
	}
	if !trusted {
		return ErrUntrusted
	}
	cmd := f.Get(name)
	if cmd == "" {
		return ErrUnknownScript
	}

	m.runMu.Lock()
	defer m.runMu.Unlock()
	ws, err = m.store.Workspace(ctx, ws.ID)
	if err != nil {
		return err
	}
	if s := State(ws.State); s != Ready && s != Running && s != Exited {
		return fmt.Errorf("%w: the workspace has no folder", ErrConflict)
	}
	if s := m.scripts[ws.ID]; s != nil && s.running {
		return ErrScriptRunning
	}
	if m.runningScripts() >= m.maxRuns {
		return ErrTooManyRunning
	}

	log, err := m.openLog(m.ScriptLogPath(ws.ID))
	if err != nil {
		return err
	}
	_, _ = log.WriteNote(fmt.Sprintf("\r\n--- tess: running %s at %s ---\r\n", name, time.Now().UTC().Format(time.RFC3339)))
	env := append(agentEnv(os.Environ(), ws), "TESSALY_REPO_PATH="+repo.Path)
	proc, err := ptyx.Start([]string{"/bin/sh", "-c", cmd}, ws.Path, env, log)
	if err != nil {
		_ = log.Close()
		return err
	}
	s := &scriptRun{name: name, proc: proc, done: make(chan struct{}), running: true}
	m.scripts[ws.ID] = s
	m.Events.Emit(ctx, events.Event{Workspace: ws.ID, Kind: events.ScriptStarted,
		Summary: "Started the " + name + " script", Data: map[string]string{"script": name}})
	// The script outlives this request, so watch must not use its context.
	go m.watchScript(ws.ID, s, log) // #nosec G118 -- see above.
	return nil
}

// watchScript waits for the script to end, records how, then starts an
// agent that waited for setup.
func (m *Manager) watchScript(id int64, s *scriptRun, log *cappedFile) {
	<-s.proc.Done()
	code := s.proc.ExitCode()
	_, _ = log.WriteNote(fmt.Sprintf("\r\n--- tess: %s exited with code %d ---\r\n", s.name, code))
	_ = log.Close()

	m.runMu.Lock()
	s.running, s.code = false, &code
	queued, agent := s.queued, s.queuedAgent
	s.queued, s.queuedAgent = nil, ""
	m.runMu.Unlock()
	close(s.done)

	ctx := context.Background()
	m.Events.Emit(ctx, events.Event{Workspace: id, Kind: events.ScriptExited,
		Summary: fmt.Sprintf("The %s script exited with code %d", s.name, code),
		Data:    map[string]string{"script": s.name, "exitCode": strconv.Itoa(code)}})
	if queued == nil {
		return
	}
	if code != 0 {
		m.Events.Emit(ctx, events.Event{Workspace: id, Kind: events.AgentStopped,
			Summary: "Setup failed, so " + agent + " did not start", Data: map[string]string{"agent": agent}})
		return
	}
	queued()
}

// queueAfterSetup makes the agent start once setup s ends well. The caller
// holds runMu.
func (m *Manager) queueAfterSetup(s *scriptRun, ws store.Workspace, agent string, argv []string, prompt string, isChat bool) error {
	if s.queued != nil {
		return fmt.Errorf("%w: %s starts when setup ends", ErrConflict, s.queuedAgent)
	}
	if err := checkMove(State(ws.State), Running); err != nil {
		return fmt.Errorf("%w: %w", ErrConflict, err)
	}
	s.queuedAgent = agent
	s.queued = func() {
		if _, err := m.startRun(context.Background(), ws, agent, argv, prompt, isChat); err != nil {
			slog.Error("start agent after setup", "workspace", ws.ID, "err", err)
			m.Events.Emit(context.Background(), events.Event{Workspace: ws.ID, Kind: events.AgentStopped,
				Summary: agent + " did not start after setup: " + err.Error(), Data: map[string]string{"agent": agent}})
		}
	}
	return nil
}

// StopScript ends the workspace's script and waits for it to exit.
func (m *Manager) StopScript(ctx context.Context, id int64) error {
	m.runMu.Lock()
	s := m.scripts[id]
	if s == nil || !s.running {
		m.runMu.Unlock()
		return ErrNoScript
	}
	// Stopping setup by hand means you do not want the agent to wait on it.
	s.queued, s.queuedAgent = nil, ""
	m.runMu.Unlock()
	s.proc.Stop(ctx, StopGrace)
	select {
	case <-s.done:
	case <-ctx.Done():
	}
	return nil
}

// stopScripts ends every script. StopAll calls it on shutdown.
func (m *Manager) stopScripts(ctx context.Context) {
	m.runMu.Lock()
	var ids []int64
	for id, s := range m.scripts {
		if s.running {
			ids = append(ids, id)
		}
	}
	m.runMu.Unlock()
	for _, id := range ids {
		_ = m.StopScript(ctx, id)
	}
}

// Script returns the last script run of workspace id, or nil.
func (m *Manager) Script(id int64) *ScriptStatus {
	m.runMu.Lock()
	defer m.runMu.Unlock()
	s := m.scripts[id]
	if s == nil {
		return nil
	}
	return &ScriptStatus{Name: s.name, Running: s.running, ExitCode: s.code, Queued: s.queuedAgent}
}

// ScriptProcess returns the running script of workspace id, or nil.
func (m *Manager) ScriptProcess(id int64) *ptyx.Process {
	m.runMu.Lock()
	defer m.runMu.Unlock()
	if s := m.scripts[id]; s != nil && s.running {
		return s.proc
	}
	return nil
}

// ScriptLogPath returns where the script output of workspace id is kept.
func (m *Manager) ScriptLogPath(id int64) string {
	return filepath.Join(m.home, "logs", "workspace-"+strconv.FormatInt(id, 10)+".scripts.log")
}

func (m *Manager) runningScripts() int {
	n := 0
	for _, s := range m.scripts {
		if s.running {
			n++
		}
	}
	return n
}
