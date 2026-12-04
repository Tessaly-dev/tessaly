// SPDX-License-Identifier: Apache-2.0

// Package hooks turns what an agent reports about itself into activity
// events. Claude Code runs "tess hook" after each tool call and at the end
// of each turn. The command passes the hook's JSON to the daemon over a
// Unix socket, ~/.tessaly/run/hooks.sock, with a secret that names the
// agent run. The daemon checks the secret, summarizes the call in one line
// and emits it on the event bus.
//
// Everything here comes from the agent, so it is treated as untrusted: it
// can only add events to the agent's own workspace, at a limited rate, and
// the bus redacts it like any other event.
package hooks

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tessaly-dev/tessaly/internal/control"
	"github.com/tessaly-dev/tessaly/internal/events"
)

// The environment variables "tess hook" reads.
const (
	EnvToken  = "TESSALY_HOOK_TOKEN" // #nosec G101 -- the name of a variable, not a secret.
	EnvSocket = "TESSALY_HOOK_SOCKET"
)

// MaxMessage is the largest hook message the daemon reads. Claude Code
// sends a tool's full input and output, which can be large, so "tess hook"
// cuts the message to fit before it sends it.
const MaxMessage = 256 << 10

// MaxPerMinute is how many events one agent run may add a minute. More
// are dropped, so a runaway agent cannot flood the activity log.
const MaxPerMinute = 120

// ioTimeout caps one hook connection.
const ioTimeout = 5 * time.Second

// SocketPath returns the hook socket path inside the data folder home.
func SocketPath(home string) string { return filepath.Join(control.Dir(home), "hooks.sock") }

// run is one agent run that may report events.
type run struct {
	workspace int64
	agent     string
	window    time.Time
	count     int
}

// Receiver hands out run secrets and turns hook messages into events.
type Receiver struct {
	bus *events.Bus
	now func() time.Time

	// Estimate, when set, prices a turn's tokens in US dollars. It reports
	// false when it has no price for the model.
	Estimate func(ctx context.Context, u Usage) (float64, bool)

	mu   sync.Mutex
	runs map[[sha256.Size]byte]*run
}

// New returns a Receiver that emits on bus.
func New(bus *events.Bus) *Receiver {
	return &Receiver{bus: bus, now: time.Now, runs: make(map[[sha256.Size]byte]*run)}
}

// Register makes a secret for one agent run in workspace ws and returns it.
// Call the returned function when the run ends, so the secret stops
// working.
func (r *Receiver) Register(ws int64, agent string) (token string, done func()) {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	token = base64.RawURLEncoding.EncodeToString(b)
	key := sha256.Sum256([]byte(token))
	r.mu.Lock()
	r.runs[key] = &run{workspace: ws, agent: agent}
	r.mu.Unlock()
	return token, func() {
		r.mu.Lock()
		delete(r.runs, key)
		r.mu.Unlock()
	}
}

// Message is what "tess hook" sends: the run secret, the hook's JSON and,
// at the end of a turn, the turn's token usage.
type Message struct {
	Token string          `json:"token"`
	Hook  json.RawMessage `json:"hook"`
	Usage *Usage          `json:"usage,omitempty"`
}

// ErrUnknownRun means the secret does not name a running agent.
var ErrUnknownRun = errors.New("unknown agent run")

// Handle checks m's secret and emits the event its hook describes. It
// returns ErrUnknownRun for a bad secret, and nil for a hook it skips or a
// run over its rate.
func (r *Receiver) Handle(ctx context.Context, m Message) error {
	key := sha256.Sum256([]byte(m.Token))
	r.mu.Lock()
	rn := r.runs[key]
	if rn == nil {
		r.mu.Unlock()
		return ErrUnknownRun
	}
	now := r.now()
	if now.Sub(rn.window) >= time.Minute {
		rn.window, rn.count = now, 0
	}
	rn.count++
	over := rn.count > MaxPerMinute
	ws, agent := rn.workspace, rn.agent
	r.mu.Unlock()
	if over {
		return nil
	}

	var h hook
	if err := json.Unmarshal(m.Hook, &h); err != nil {
		return fmt.Errorf("bad hook JSON: %w", err)
	}
	e, ok := h.event(agent)
	if !ok {
		return nil
	}
	if e.Kind == events.AgentTurnEnded && m.Usage != nil && m.Usage.valid() {
		m.Usage.data(e.Data)
		e.Summary += ", " + shortCount(m.Usage.Total()) + " tokens"
		if r.Estimate != nil {
			if usd, ok := r.Estimate(ctx, *m.Usage); ok {
				e.Data["cost_usd"] = strconv.FormatFloat(usd, 'f', 6, 64)
				e.Summary += ", " + dollars(usd)
			}
		}
	}
	e.Workspace = ws
	r.bus.Emit(ctx, e)
	return nil
}

// hook holds the fields Tessaly reads from a Claude Code hook.
type hook struct {
	Event      string          `json:"hook_event_name"`
	Tool       string          `json:"tool_name"`
	Input      json.RawMessage `json:"tool_input"`
	CWD        string          `json:"cwd"`
	SessionID  string          `json:"session_id"`
	Transcript string          `json:"transcript_path"`
}

// event turns h into an activity event, or reports false for a hook that
// Tessaly does not log.
func (h hook) event(agent string) (events.Event, bool) {
	data := map[string]string{"agent": agent, "source": "agent"}
	switch h.Event {
	case "PostToolUse":
		if h.Tool == "" {
			return events.Event{}, false
		}
		data["tool"] = h.Tool
		return events.Event{Kind: events.AgentTool, Summary: h.summary(), Data: data}, true
	case "Stop":
		return events.Event{Kind: events.AgentTurnEnded, Summary: agent + " finished its turn", Data: data}, true
	}
	return events.Event{}, false
}

// summary says in one line what a tool call did.
func (h hook) summary() string {
	var in struct {
		Command      string `json:"command"`
		FilePath     string `json:"file_path"`
		NotebookPath string `json:"notebook_path"`
		Path         string `json:"path"`
		Pattern      string `json:"pattern"`
		URL          string `json:"url"`
		Query        string `json:"query"`
		Description  string `json:"description"`
	}
	_ = json.Unmarshal(h.Input, &in)
	file := h.relative(in.FilePath + in.NotebookPath)
	switch h.Tool {
	case "Bash":
		return "Ran " + firstLine(in.Command)
	case "Edit", "MultiEdit", "NotebookEdit":
		return "Edited " + file
	case "Write":
		return "Wrote " + file
	case "Read":
		return "Read " + file
	case "Grep", "Glob":
		return "Searched for " + firstLine(in.Pattern)
	case "WebFetch":
		return "Fetched " + firstLine(in.URL)
	case "WebSearch":
		return "Searched the web for " + firstLine(in.Query)
	case "Task":
		return "Started a subagent: " + firstLine(in.Description)
	}
	return "Used " + firstLine(h.Tool)
}

// relative shows path relative to the agent's folder when it is inside it.
func (h hook) relative(path string) string {
	if h.CWD != "" {
		if rel, err := filepath.Rel(h.CWD, path); err == nil && !strings.HasPrefix(rel, "..") {
			return rel
		}
	}
	return path
}

// firstLine returns the first line of s, cut to 200 bytes.
func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	if len(s) > 200 {
		s = strings.ToValidUTF8(s[:200], "") + "…"
	}
	return s
}

// Listen opens the hook socket in home with mode 0600. Take the daemon
// lock first, because the old socket file is removed.
func Listen(home string) (net.Listener, error) {
	path := SocketPath(home)
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("remove old hook socket: %w", err)
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, fmt.Errorf("hook socket: %w", err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		_ = ln.Close()
		return nil, fmt.Errorf("hook socket: %w", err)
	}
	return ln, nil
}

// Serve reads one message per connection on ln until ctx ends. Callers
// running as another OS user are refused.
func (r *Receiver) Serve(ctx context.Context, ln net.Listener) {
	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()
	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() == nil {
				slog.Error("hook socket stopped", "err", err)
			}
			return
		}
		go r.serveConn(ctx, conn)
	}
}

func (r *Receiver) serveConn(ctx context.Context, conn net.Conn) {
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(ioTimeout))
	uc, ok := conn.(*net.UnixConn)
	if !ok {
		return
	}
	if uid, err := control.PeerUID(uc); err != nil || uid != os.Getuid() {
		slog.Warn("hook socket refused a caller", "uid", uid, "err", err)
		return
	}
	line, err := bufio.NewReader(io.LimitReader(conn, MaxMessage+1)).ReadBytes('\n')
	if err != nil || len(line) > MaxMessage {
		return
	}
	var m Message
	if err := json.Unmarshal(line, &m); err != nil {
		return
	}
	if err := r.Handle(ctx, m); err != nil {
		slog.Warn("hook refused", "err", err)
	}
}

// Send passes one hook's JSON to the daemon, for "tess hook". At the end of
// a turn it adds the turn's token usage from the agent's transcript, so the
// daemon never opens a file the agent names. It cuts a tool's output away
// when the message is too big, since Tessaly does not log it.
func Send(socket, token string, hookJSON []byte) error {
	var usage *Usage
	var h hook
	if json.Unmarshal(hookJSON, &h) == nil && h.Event == "Stop" && h.Transcript != "" {
		if u, err := TurnUsage(h.Transcript); err == nil {
			usage = &u
		}
	}
	if len(hookJSON) > MaxMessage-1024 {
		hookJSON = trim(hookJSON)
	}
	msg, err := json.Marshal(Message{Token: token, Hook: hookJSON, Usage: usage})
	if err != nil {
		return err
	}
	conn, err := net.DialTimeout("unix", socket, 2*time.Second)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := conn.Write(append(msg, '\n')); err != nil {
		return err
	}
	// Wait for the daemon to close the connection. On macOS the daemon can
	// only read the caller's user while the connection is open.
	if uc, ok := conn.(*net.UnixConn); ok {
		_ = uc.CloseWrite()
	}
	_, _ = io.Copy(io.Discard, conn)
	return nil
}

// trim keeps only the hook fields Tessaly reads.
func trim(hookJSON []byte) []byte {
	var h hook
	if err := json.Unmarshal(hookJSON, &h); err != nil {
		return []byte("{}")
	}
	if len(h.Input) > 16<<10 {
		h.Input = nil
	}
	out, _ := json.Marshal(struct {
		Event string          `json:"hook_event_name"`
		Tool  string          `json:"tool_name"`
		Input json.RawMessage `json:"tool_input,omitempty"`
		CWD   string          `json:"cwd"`
	}{h.Event, h.Tool, h.Input, h.CWD})
	return out
}
