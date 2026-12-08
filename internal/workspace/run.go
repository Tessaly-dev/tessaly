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
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/tessaly-dev/tessaly/internal/agent"
	"github.com/tessaly-dev/tessaly/internal/chat"
	"github.com/tessaly-dev/tessaly/internal/events"
	"github.com/tessaly-dev/tessaly/internal/ptyx"
	"github.com/tessaly-dev/tessaly/internal/store"
)

// StopGrace is how long an agent gets to exit after SIGTERM before SIGKILL.
const StopGrace = 10 * time.Second

// MaxRunning is how many agents may run at once. Each one is a process
// with up to ptyx.BufferSize of output in memory.
const MaxRunning = 16

// MaxTranscript is the largest a transcript file grows. A run that starts
// with a full transcript moves it to workspace-<id>.log.1, replacing the
// older one, and a run that fills it stops writing to it. The live terminal
// keeps working either way.
const MaxTranscript = 64 << 20

// DefaultIdleAfter is how long a running agent must stay silent before Tessaly
// counts it as waiting for you. Agents print while they work, so a quiet
// terminal usually means a prompt that wants an answer. It is a guess: the
// generic adapter cannot read the agent's output.
const DefaultIdleAfter = 5 * time.Second

// ErrNotRunning means no agent runs in the workspace.
var ErrNotRunning = errors.New("no agent is running in this workspace")

// ErrTooManyRunning means MaxRunning agents run already.
var ErrTooManyRunning = fmt.Errorf("%d agents are running already. Stop one first", MaxRunning)

// Start runs argv as the workspace's agent, in its worktree, under a
// pseudo-terminal. Output is kept in memory and appended to the transcript
// at ~/.tessaly/logs/workspace-<id>.log. If argv holds PromptPath(ws.ID),
// Start writes prompt to that file first, and the file is deleted when the
// agent exits.
func (m *Manager) Start(ctx context.Context, ws store.Workspace, agentName string, argv []string, prompt string) (store.Workspace, error) {
	return m.startRun(ctx, ws, agentName, argv, prompt, false)
}

// StartChat runs argv, an agent that speaks ACP, as the workspace's agent.
// prompt, if not empty, is its first message. The agent reopens the
// workspace's last conversation when it can, and the chat is kept at
// ChatLogPath.
func (m *Manager) StartChat(ctx context.Context, ws store.Workspace, agentName string, argv []string, prompt string) (store.Workspace, error) {
	return m.startRun(ctx, ws, agentName, argv, prompt, true)
}

func (m *Manager) startRun(ctx context.Context, ws store.Workspace, agentName string, argv []string, prompt string, isChat bool) (store.Workspace, error) {
	m.runMu.Lock()
	defer m.runMu.Unlock()

	ws, err := m.store.Workspace(ctx, ws.ID)
	if err != nil {
		return ws, err
	}
	if s := m.scripts[ws.ID]; s != nil && s.running && s.name == "setup" {
		return ws, m.queueAfterSetup(s, ws, agentName, argv, prompt, isChat)
	}
	ws, err = m.start(ctx, ws, agentName, argv, prompt, isChat)
	if err == nil {
		data := map[string]string{"agent": agentName}
		if first := firstLine(prompt); first != "" {
			data["prompt"] = first
		}
		m.Events.Emit(ctx, events.Event{Workspace: ws.ID, Kind: events.AgentStarted, Summary: "Started " + agentName, Data: data})
	}
	return ws, err
}

// firstLine returns the first non-blank line of s, cut to 200 bytes.
func firstLine(s string) string {
	for line := range strings.Lines(s) {
		if line = strings.TrimSpace(line); line != "" {
			if len(line) > 200 {
				line = strings.ToValidUTF8(line[:200], "") + "…"
			}
			return line
		}
	}
	return ""
}

// ErrNotInterrupted means the workspace's last run was not cut off by tess
// stopping, so there is nothing to resume.
var ErrNotInterrupted = errors.New("only a run that tess cut off when it stopped can resume")

// Resume runs argv, the agent's resume command, in a workspace whose last
// run tess interrupted. It runs as the same agent as that run.
func (m *Manager) Resume(ctx context.Context, id int64, argv []string) (store.Workspace, error) {
	m.runMu.Lock()
	defer m.runMu.Unlock()

	ws, err := m.store.Workspace(ctx, id)
	if err != nil {
		return ws, err
	}
	if ws.State != string(Exited) || ws.Ended != EndInterrupted {
		return ws, fmt.Errorf("%w: %w", ErrConflict, ErrNotInterrupted)
	}
	ws, err = m.start(ctx, ws, ws.Agent, argv, "", false)
	if err == nil {
		m.Events.Emit(ctx, events.Event{Workspace: ws.ID, Kind: events.AgentResumed, Summary: "Resumed " + ws.Agent,
			Data: map[string]string{"agent": ws.Agent}})
	}
	return ws, err
}

// start runs argv in ws, under a terminal or, if isChat, as an ACP chat. ws
// must be fresh from the store, and the caller must hold runMu.
func (m *Manager) start(ctx context.Context, ws store.Workspace, agentName string, argv []string, prompt string, isChat bool) (store.Workspace, error) {
	if err := checkMove(State(ws.State), Running); err != nil {
		return ws, fmt.Errorf("%w: %w", ErrConflict, err)
	}
	if len(m.runs) >= m.maxRuns {
		return ws, ErrTooManyRunning
	}

	if slices.Contains(argv, m.PromptPath(ws.ID)) {
		if err := m.writePrompt(ws.ID, prompt); err != nil {
			return ws, err
		}
	}
	started := false
	defer func() {
		if !started {
			m.removePrompt(ws.ID)
		}
	}()

	transcript, err := m.openTranscript(ws.ID)
	if err != nil {
		return ws, err
	}
	header := fmt.Sprintf("\r\n--- tess: starting %s at %s ---\r\n", agentName, time.Now().UTC().Format(time.RFC3339))
	_, _ = transcript.Write([]byte(header))

	r := &run{recorded: make(chan struct{}), end: EndExited, hooksDone: func() {}}
	if isChat {
		id, agent := ws.ID, agentName
		s, err := chat.Start(chat.Options{
			Argv: argv, Dir: ws.Path, Env: agentEnv(os.Environ(), ws), Stderr: transcript,
			Log: m.ChatLogPath(ws.ID), Prompt: prompt, Mode: ws.PermissionMode,
			Notify: func(n chat.Note) { m.chatNote(id, agent, n) },
		})
		if err != nil {
			_ = transcript.Close()
			return ws, err
		}
		r.proc, r.chat = s, s
	} else {
		argv = agent.WithMode(argv, ws.PermissionMode)
		argv, env, hooksDone, err := m.withHooks(ws, agentName, argv, agentEnv(os.Environ(), ws))
		if err != nil {
			_ = transcript.Close()
			return ws, err
		}
		proc, err := ptyx.Start(argv, ws.Path, env, transcript)
		if err != nil {
			hooksDone()
			_ = transcript.Close()
			return ws, err
		}
		r.proc, r.tty, r.hooksDone = proc, proc, hooksDone
	}
	fail := func(err error) (store.Workspace, error) {
		r.hooksDone()
		r.proc.Stop(ctx, 0)
		_ = transcript.Close()
		return ws, err
	}
	if err := m.store.SetWorkspaceRun(ctx, ws.ID, agentName, nil, ""); err != nil {
		return fail(err)
	}
	if err := m.store.SetWorkspaceChat(ctx, ws.ID, isChat); err != nil {
		return fail(err)
	}
	ws, err = m.move(ctx, ws, Running, "")
	if err != nil {
		return fail(err)
	}
	ws.Agent, ws.ExitCode, ws.Ended, ws.Chat = agentName, nil, "", isChat

	started = true
	m.runs[ws.ID] = r
	// The agent outlives this request, so watch must not use its context.
	go m.watch(ws, r, transcript) // #nosec G118 -- see above.
	return ws, nil
}

// agentProc is a running agent, under a terminal or as a chat.
type agentProc interface {
	Done() <-chan struct{}
	ExitCode() int
	Stop(ctx context.Context, grace time.Duration)
	Pid() int
	LastOutput() time.Time
}

// run is one agent process and a channel that closes once its exit is stored.
type run struct {
	proc agentProc
	// Exactly one of tty and chat is set: the same process as proc.
	tty      *ptyx.Process
	chat     *chat.Session
	recorded chan struct{}
	// end is how the run ends, unless the agent exits first. Stop and
	// StopAll set it. Guarded by Manager.runMu.
	end string
	// hooksDone ends the run's hook secret.
	hooksDone func()
}

// watch waits for the agent to exit, then records how it ended.
func (m *Manager) watch(ws store.Workspace, r *run, transcript *cappedFile) {
	defer close(r.recorded)
	if r.tty != nil {
		m.watchIdle(ws, r.tty)
	} else {
		<-r.proc.Done()
	}
	r.hooksDone()
	code := r.proc.ExitCode()
	_, _ = transcript.WriteNote(fmt.Sprintf("\r\n--- tess: exited with code %d ---\r\n", code))
	_ = transcript.Close()
	m.removePrompt(ws.ID)

	m.runMu.Lock()
	defer m.runMu.Unlock()
	delete(m.runs, ws.ID)
	// Use a fresh context: the request that started the agent is long gone.
	ctx := context.Background()
	if err := m.store.SetWorkspaceRun(ctx, ws.ID, ws.Agent, &code, r.end); err != nil {
		slog.Error("record agent exit", "workspace", ws.ID, "err", err)
	}
	ws.State = string(Running)
	if _, err := m.move(ctx, ws, Exited, ""); err != nil {
		slog.Error("record agent exit", "workspace", ws.ID, "err", err)
	}
	e := events.Event{Workspace: ws.ID, Kind: events.AgentExited,
		Summary: fmt.Sprintf("%s exited with code %d", ws.Agent, code),
		Data:    map[string]string{"agent": ws.Agent, "exitCode": strconv.Itoa(code), "ended": r.end}}
	switch r.end {
	case EndStopped:
		e.Kind, e.Summary = events.AgentStopped, "You stopped "+ws.Agent
	case EndInterrupted:
		e.Kind, e.Summary = events.AgentStopped, "tess stopped "+ws.Agent+" as it shut down"
	}
	m.Events.Emit(ctx, e)
}

// watchIdle returns once proc exits. Until then it emits AgentWaiting each
// time the agent goes quiet for m.IdleAfter, which usually means it ended a
// turn and waits for you. That event also takes a checkpoint.
func (m *Manager) watchIdle(ws store.Workspace, proc *ptyx.Process) {
	every := min(m.IdleAfter/2, time.Second)
	if every <= 0 {
		every = time.Second
	}
	t := time.NewTicker(every)
	defer t.Stop()
	quiet := false
	for {
		select {
		case <-proc.Done():
			return
		case <-t.C:
			last := proc.LastOutput()
			now := time.Since(last) >= m.IdleAfter
			if now && !quiet {
				m.Events.Emit(context.Background(), events.Event{Workspace: ws.ID, Kind: events.AgentWaiting,
					Summary: ws.Agent + " went quiet and is probably waiting for you",
					Data:    map[string]string{"agent": ws.Agent}})
			}
			quiet = now
		}
	}
}

// chatNote records that a chat agent waits for you. A chat agent says so
// itself, so unlike a terminal agent there is no guessing from quiet output.
func (m *Manager) chatNote(id int64, agent string, n chat.Note) {
	e := events.Event{Workspace: id, Kind: events.AgentWaiting, Summary: agent + " " + n.Text,
		Data: map[string]string{"agent": agent}}
	if n.Approval {
		e.Kind = events.AgentApproval
	}
	m.Events.Emit(context.Background(), e)
}

// Stop ends the workspace's agent: SIGTERM, then SIGKILL after StopGrace.
// It returns once the agent has exited.
func (m *Manager) Stop(ctx context.Context, id int64) error {
	m.runMu.Lock()
	r := m.runs[id]
	if r != nil {
		r.end = EndStopped
	}
	m.runMu.Unlock()
	if r == nil {
		return ErrNotRunning
	}
	r.stop(ctx)
	return nil
}

// StopAll ends every running agent and waits for them. Call it on shutdown.
// Their runs count as interrupted.
func (m *Manager) StopAll(ctx context.Context) {
	m.runMu.Lock()
	runs := make([]*run, 0, len(m.runs))
	for _, r := range m.runs {
		r.end = EndInterrupted
		runs = append(runs, r)
	}
	m.runMu.Unlock()

	var wg sync.WaitGroup
	for _, r := range runs {
		wg.Go(func() { r.stop(ctx) })
	}
	wg.Go(func() { m.stopScripts(ctx) })
	wg.Wait()
}

// stop ends the process and waits until its exit is stored.
func (r *run) stop(ctx context.Context) {
	r.proc.Stop(ctx, StopGrace)
	select {
	case <-r.recorded:
	case <-ctx.Done():
	}
}

// Process returns the running terminal agent of workspace id, or nil.
func (m *Manager) Process(id int64) *ptyx.Process {
	m.runMu.Lock()
	defer m.runMu.Unlock()
	if r := m.runs[id]; r != nil {
		return r.tty
	}
	return nil
}

// Chat returns the running chat agent of workspace id, or nil.
func (m *Manager) Chat(id int64) *chat.Session {
	m.runMu.Lock()
	defer m.runMu.Unlock()
	if r := m.runs[id]; r != nil {
		return r.chat
	}
	return nil
}

// modeNames are the permission modes as the activity log shows them.
var modeNames = map[string]string{
	agent.Supervised: "Supervised",
	agent.AutoEdit:   "Auto-accept edits",
	agent.FullAccess: "Full access",
}

// SetPermissionMode stores the permission mode of workspace id. A running
// chat agent follows it from its next permission request. A terminal
// agent gets it as flags, so it follows it from its next start.
func (m *Manager) SetPermissionMode(ctx context.Context, id int64, mode string) (store.Workspace, error) {
	if !agent.ValidMode(mode) {
		return store.Workspace{}, ErrBadMode
	}
	m.runMu.Lock()
	defer m.runMu.Unlock()
	ws, err := m.store.Workspace(ctx, id)
	if err != nil || ws.PermissionMode == mode {
		return ws, err
	}
	if err := m.store.SetWorkspaceMode(ctx, id, mode); err != nil {
		return ws, err
	}
	ws.PermissionMode = mode
	if r := m.runs[id]; r != nil && r.chat != nil {
		r.chat.SetPermissionMode(mode)
	}
	m.Events.Emit(ctx, events.Event{Workspace: id, Kind: events.PermissionsChanged,
		Summary: "Permissions set to " + modeNames[mode], Data: map[string]string{"mode": mode}})
	return ws, nil
}

// ErrBadMode means the permission mode is not one of agent.Modes.
var ErrBadMode = errors.New("the permission mode must be supervised, auto-edit or full")

// ChatLogPath returns where the chat of workspace id is kept.
func (m *Manager) ChatLogPath(id int64) string {
	return filepath.Join(m.home, "logs", "workspace-"+strconv.FormatInt(id, 10)+".chat.jsonl")
}

// AgentPIDs returns the process IDs of every running agent. Each agent leads
// its own session, so these are also the session IDs of their children.
func (m *Manager) AgentPIDs() []int {
	m.runMu.Lock()
	defer m.runMu.Unlock()
	pids := make([]int, 0, len(m.runs))
	for _, r := range m.runs {
		pids = append(pids, r.proc.Pid())
	}
	return pids
}

// Waiting reports whether workspace id has a running agent that waits for
// you. A chat agent says so. A terminal agent counts as waiting once it has
// printed nothing for m.IdleAfter.
func (m *Manager) Waiting(id int64) bool {
	if s := m.Chat(id); s != nil {
		return s.Waiting()
	}
	proc := m.Process(id)
	return proc != nil && time.Since(proc.LastOutput()) >= m.IdleAfter
}

// Approval reports whether the chat agent of workspace id waits for you to
// answer a permission request.
func (m *Manager) Approval(id int64) bool {
	s := m.Chat(id)
	return s != nil && s.Approval()
}

// TranscriptPath returns where the transcript of workspace id is kept.
func (m *Manager) TranscriptPath(id int64) string {
	return filepath.Join(m.home, "logs", "workspace-"+strconv.FormatInt(id, 10)+".log")
}

// PromptPath returns where the prompt of workspace id is written for an agent
// whose command holds "{prompt_file}".
func (m *Manager) PromptPath(id int64) string {
	return filepath.Join(m.home, "prompts", "workspace-"+strconv.FormatInt(id, 10)+".txt")
}

// writePrompt writes prompt to PromptPath(id) with mode 0600 in a 0700
// folder, refusing to follow a symlink there.
func (m *Manager) writePrompt(id int64, prompt string) error {
	path := m.PromptPath(id)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create prompts folder: %w", err)
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC|syscall.O_NOFOLLOW, 0o600) // #nosec G304 -- path is built from the workspace id.
	if err != nil {
		return fmt.Errorf("write prompt file: %w", err)
	}
	if _, err := f.WriteString(prompt); err != nil {
		_ = f.Close()
		return fmt.Errorf("write prompt file: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("write prompt file: %w", err)
	}
	return nil
}

func (m *Manager) removePrompt(id int64) {
	if err := os.Remove(m.PromptPath(id)); err != nil && !errors.Is(err, os.ErrNotExist) {
		slog.Error("remove prompt file", "workspace", id, "err", err)
	}
}

// openTranscript opens the transcript of workspace id for appending. If it
// is full, it moves it to <path>.1 first and starts a new one.
func (m *Manager) openTranscript(id int64) (*cappedFile, error) {
	return m.openLog(m.TranscriptPath(id))
}

// openLog opens the log at path for appending. If it is full, it moves it
// to <path>.1 first and starts a new one.
func (m *Manager) openLog(path string) (*cappedFile, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create logs folder: %w", err)
	}
	if info, err := os.Lstat(path); err == nil && info.Size() >= m.maxTranscript {
		if err := os.Rename(path, path+".1"); err != nil {
			return nil, fmt.Errorf("rotate transcript: %w", err)
		}
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600) // #nosec G304 -- path is built from the workspace id.
	if err != nil {
		return nil, fmt.Errorf("open transcript: %w", err)
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("open transcript: %w", err)
	}
	return &cappedFile{f: f, size: info.Size(), max: m.maxTranscript}, nil
}

// cappedFile is a transcript that stops growing at max bytes. Writes past
// that are dropped, after one note that says so.
type cappedFile struct {
	f    *os.File
	size int64
	max  int64
	full bool
}

// fullNote ends a transcript that reached its size limit.
const fullNote = "\r\n--- tess: transcript full, later output is not saved ---\r\n"

// Write appends b up to the limit, then drops the rest. It reports all of b
// as written, so a full transcript never stops the agent's output.
func (c *cappedFile) Write(b []byte) (int, error) {
	if c.full {
		return len(b), nil
	}
	room := c.max - c.size
	if int64(len(b)) <= room {
		n, err := c.f.Write(b)
		c.size += int64(n)
		return n, err
	}
	c.full = true
	_, _ = c.f.Write(b[:max(room, 0)])
	_, _ = c.f.WriteString(fullNote)
	c.size = c.max
	return len(b), nil
}

// WriteNote appends a short Tessaly line even when the file is full, so
// the transcript always records how the run ended.
func (c *cappedFile) WriteNote(s string) (int, error) { return c.f.WriteString(s) }

func (c *cappedFile) Close() error { return c.f.Close() }

// agentEnv returns the environment for an agent: the daemon's own, without
// Tessaly and git variables, plus a terminal type and the workspace name.
func agentEnv(environ []string, ws store.Workspace) []string {
	env := make([]string, 0, len(environ)+3)
	for _, kv := range environ {
		if strings.HasPrefix(kv, "TESSALY_") || strings.HasPrefix(kv, "GIT_") || strings.HasPrefix(kv, "TERM=") {
			continue
		}
		env = append(env, kv)
	}
	return append(env,
		"TERM=xterm-256color",
		"TESSALY_WORKSPACE="+ws.Slug,
		"TESSALY_BRANCH="+ws.Branch,
	)
}
