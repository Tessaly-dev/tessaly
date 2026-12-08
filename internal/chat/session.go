// SPDX-License-Identifier: Apache-2.0

// Package chat runs an agent that speaks ACP, the Agent Client Protocol,
// and turns what it says into chat items: messages, thoughts, tool calls,
// plans and permission requests.
//
// The agent is untrusted. Tessaly offers it no client powers: it cannot ask
// the daemon to read or write files or run commands, so it works in its
// worktree with its own rights, as a terminal agent does. Everything it
// sends is capped and cleaned of control characters, and the UI renders
// it as text, never as HTML.
package chat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"

	"github.com/tessaly-dev/tessaly/internal/agent"
)

// MaxMessage caps a message you send.
const MaxMessage = 32 << 10

// setupTimeout caps how long the agent may take to start a session.
const setupTimeout = 2 * time.Minute

// callTimeout caps a quick request, such as changing the mode.
const callTimeout = 30 * time.Second

// subBuffer is how many updates a subscriber may fall behind before it is
// dropped. It can subscribe again for a fresh snapshot.
const subBuffer = 512

// maxMemory caps how many items a session holds, counting earlier runs.
const maxMemory = 2000

// Errors the API turns into replies.
var (
	ErrBusy       = errors.New("the agent is still working on your last message. Wait for it, or stop the turn")
	ErrNotReady   = errors.New("the agent is still starting")
	ErrBadMessage = errors.New("the message must be 1 byte to 32 KiB of text without NUL bytes")
	ErrNoSuchAsk  = errors.New("no such request, or it was already answered")
	ErrNoSuchItem = errors.New("no such choice")
	// ErrNeedsFresh means an "always allow" answer needs the caller to
	// confirm it is you, with a fresh passkey check.
	ErrNeedsFresh = errors.New("always allowing needs a fresh passkey check")
)

// Options say how to run an agent.
type Options struct {
	Argv []string
	Dir  string // the worktree, where the agent runs
	Env  []string
	// Stderr gets the agent's error output, for the transcript.
	Stderr io.Writer
	// Log is the chat log file. Earlier runs' items load from it, and a
	// new run continues the agent's last session when the agent can.
	Log    string
	MaxLog int64
	// Prompt, if not empty, is sent as the first message.
	Prompt string
	// Mode is the workspace's permission mode. Permission requests it
	// allows are answered "allow once" for you. Empty means supervised.
	Mode string
	// Notify is told when the agent waits for you. It runs on the
	// session's own goroutine, without locks held.
	Notify func(Note)
}

// Note tells the caller the agent waits for you.
type Note struct {
	// Approval is true when the agent asks permission, false when it ended
	// its turn.
	Approval bool
	Text     string
}

// State is the session's live state.
type State struct {
	Running bool     `json:"running"`
	Ready   bool     `json:"ready"`
	Working bool     `json:"working"`
	Mode    string   `json:"mode,omitempty"`
	Modes   []Choice `json:"modes,omitempty"`
	Model   string   `json:"model,omitempty"`
	Models  []Choice `json:"models,omitempty"`
	// Commands are the slash commands and skills the agent offers.
	Commands []Command `json:"commands,omitempty"`
}

// Command is a slash command the agent offers, such as /review. Hint
// describes the text that may follow it.
type Command struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Hint        string `json:"hint,omitempty"`
}

// maxCommands caps the commands kept from one update.
const maxCommands = 200

// Choice is a mode or model the agent offers.
type Choice struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// update is what subscribers get, as JSON: a whole item, more text for an
// item, or the state.
type update struct {
	Type  string `json:"type"` // item, append or state
	Item  *Item  `json:"item,omitempty"`
	ID    string `json:"id,omitempty"`
	Text  string `json:"text,omitempty"`
	State *State `json:"state,omitempty"`
}

// Session is one run of an ACP agent.
type Session struct {
	opts   Options
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	rpc    *conn
	done   chan struct{}
	stderr *tailBuffer
	// prefix makes item ids unique across runs.
	prefix string

	mu         sync.Mutex
	mode       string
	sessionID  string
	state      State
	items      []*Item
	index      map[string]*Item
	stream     *Item // the message or thought being streamed
	plan       *Item // this turn's plan
	asks       map[string]json.RawMessage
	seq        int
	subs       map[chan []byte]struct{}
	log        *logFile
	dirty      map[string]bool
	loading    bool
	lastOutput time.Time
	exitCode   int
}

// Start runs the agent and starts a session in the background.
func Start(o Options) (*Session, error) {
	if len(o.Argv) == 0 {
		return nil, errors.New("empty command")
	}
	prior, priorID, err := ReadLog(o.Log)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	log, err := openLog(o.Log, o.MaxLog)
	if err != nil {
		return nil, err
	}

	cmd := exec.Command(o.Argv[0], o.Argv[1:]...) // #nosec G204 -- argv comes from the user's own agent settings, and no shell is involved.
	cmd.Dir, cmd.Env = o.Dir, o.Env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	stderr := &tailBuffer{max: 4 << 10}
	if o.Stderr != nil {
		cmd.Stderr = io.MultiWriter(o.Stderr, stderr)
	} else {
		cmd.Stderr = stderr
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		_ = log.close()
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = log.close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		_ = log.close()
		return nil, fmt.Errorf("start %s: %w", o.Argv[0], err)
	}

	s := &Session{
		opts:       o,
		mode:       o.Mode,
		cmd:        cmd,
		stdin:      stdin,
		rpc:        newConn(stdin),
		done:       make(chan struct{}),
		stderr:     stderr,
		prefix:     strconv.FormatInt(time.Now().UnixNano(), 36) + "-",
		state:      State{Running: true},
		index:      make(map[string]*Item),
		asks:       make(map[string]json.RawMessage),
		subs:       make(map[chan []byte]struct{}),
		log:        log,
		dirty:      make(map[string]bool),
		lastOutput: time.Now(),
	}
	for i := range prior {
		s.items = append(s.items, &prior[i])
		s.index[prior[i].ID] = &prior[i]
	}
	read := make(chan struct{})
	go func() {
		defer close(read)
		s.rpc.read(stdout, s.handle)
	}()
	go s.wait(read)
	go s.setup(priorID)
	return s, nil
}

// wait records the exit once the agent's output has ended.
func (s *Session) wait(read <-chan struct{}) {
	<-read
	err := s.cmd.Wait()
	code := 0
	if err != nil {
		code = -1
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			code = exit.ExitCode()
		}
	}

	s.mu.Lock()
	s.exitCode = code
	s.state.Running, s.state.Working, s.state.Ready = false, false, false
	for id := range s.asks {
		delete(s.asks, id)
		if it := s.index[id]; it != nil && it.Ask.Chosen == "" {
			it.Ask.Chosen = "cancelled"
			s.publish(it)
		}
	}
	if code != 0 {
		text := fmt.Sprintf("The agent exited with code %d.", code)
		if last := s.stderr.lastLine(); last != "" {
			text += " Its last error line: " + last
		}
		s.add(&Item{Kind: KindNotice, Text: text})
	}
	s.flush()
	s.broadcastState()
	for ch := range s.subs {
		close(ch)
		delete(s.subs, ch)
	}
	_ = s.log.close()
	s.mu.Unlock()
	close(s.done)
}

// ACP replies Tessaly reads.
type modesInfo struct {
	CurrentModeID  string `json:"currentModeId"`
	AvailableModes []struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		Description string `json:"description"`
	} `json:"availableModes"`
}

type modelsInfo struct {
	CurrentModelID  string `json:"currentModelId"`
	AvailableModels []struct {
		ModelID     string `json:"modelId"`
		Name        string `json:"name"`
		Description string `json:"description"`
	} `json:"availableModels"`
}

type sessionInfo struct {
	SessionID string      `json:"sessionId"`
	Modes     *modesInfo  `json:"modes"`
	Models    *modelsInfo `json:"models"`
}

// setup starts or reopens a session, then sends the first message.
func (s *Session) setup(priorID string) {
	ctx, cancel := context.WithTimeout(context.Background(), setupTimeout)
	defer cancel()

	var init struct {
		ProtocolVersion   int `json:"protocolVersion"`
		AgentCapabilities struct {
			LoadSession bool `json:"loadSession"`
		} `json:"agentCapabilities"`
	}
	err := s.rpc.call(ctx, "initialize", map[string]any{
		"protocolVersion": 1,
		// Tessaly offers no file or terminal access. The agent uses its own.
		"clientCapabilities": map[string]any{
			"fs":       map[string]bool{"readTextFile": false, "writeTextFile": false},
			"terminal": false,
		},
		"clientInfo": map[string]string{"name": "tessaly"},
	}, &init)
	if err != nil {
		s.fail("The agent did not start a chat: " + errText(err) + ". Check that this agent speaks ACP.")
		return
	}
	if init.ProtocolVersion != 1 {
		s.fail(fmt.Sprintf("The agent speaks ACP version %d. Tessaly speaks version 1.", init.ProtocolVersion))
		return
	}

	params := map[string]any{"cwd": s.opts.Dir, "mcpServers": []any{}}
	var info sessionInfo
	if priorID != "" && init.AgentCapabilities.LoadSession {
		s.mu.Lock()
		s.loading = true
		s.mu.Unlock()
		load := map[string]any{"sessionId": priorID, "cwd": s.opts.Dir, "mcpServers": []any{}}
		err = s.rpc.call(ctx, "session/load", load, &info)
		s.mu.Lock()
		s.loading = false
		s.mu.Unlock()
		if err == nil {
			info.SessionID = priorID
		} else {
			s.note("The agent could not reopen the last conversation, so this is a new one.")
		}
	}
	if info.SessionID == "" {
		info = sessionInfo{}
		err = s.rpc.call(ctx, "session/new", params, &info)
		var rerr *rpcError
		if errors.As(err, &rerr) && rerr.Code == codeAuthRequired {
			s.fail("The agent needs you to sign in. Run it once in a terminal to sign in, then start it again.")
			return
		}
		if err != nil || info.SessionID == "" {
			s.fail("The agent did not start a chat: " + errText(err))
			return
		}
	}

	s.mu.Lock()
	s.sessionID = info.SessionID
	s.log.writeSession(info.SessionID)
	s.state.Ready = true
	s.state.Modes, s.state.Mode = nil, ""
	if m := info.Modes; m != nil {
		for _, c := range m.AvailableModes {
			s.state.Modes = append(s.state.Modes, choice(c.ID, c.Name, c.Description))
		}
		s.state.Mode = clean(m.CurrentModeID)
	}
	if m := info.Models; m != nil {
		for _, c := range m.AvailableModels {
			s.state.Models = append(s.state.Models, choice(c.ModelID, c.Name, c.Description))
		}
		s.state.Model = clean(m.CurrentModelID)
	}
	s.broadcastState()
	s.mu.Unlock()

	if s.opts.Prompt != "" {
		if err := s.Send(s.opts.Prompt); err != nil {
			s.note("Could not send your task: " + err.Error())
		}
	} else {
		s.tell(Note{Text: "is ready for your message"})
	}
}

func choice(id, name, desc string) Choice {
	c := Choice{ID: clean(id), Name: clean(name), Description: clean(desc)}
	c.ID, _ = capFront(c.ID, 200)
	c.Name, _ = capFront(c.Name, 200)
	c.Description, _ = capFront(c.Description, 500)
	if c.Name == "" {
		c.Name = c.ID
	}
	return c
}

// commands keeps the agent's commands whose names are a single word,
// without the leading slash, cleaned and capped.
func commands(u sessionUpdate) []Command {
	var list []Command
	seen := map[string]bool{}
	for _, c := range u.Commands {
		if len(list) == maxCommands {
			break
		}
		name := strings.TrimPrefix(clean(c.Name), "/")
		if name == "" || len(name) > 64 || strings.ContainsFunc(name, unicode.IsSpace) || seen[name] {
			continue
		}
		seen[name] = true
		cmd := Command{Name: name}
		cmd.Description, _ = capFront(clean(c.Description), 500)
		if c.Input != nil {
			cmd.Hint, _ = capFront(clean(c.Input.Hint), 200)
		}
		list = append(list, cmd)
	}
	return list
}

// fail adds a notice and stops the agent.
func (s *Session) fail(text string) {
	s.note(text)
	go s.Stop(context.Background(), 5*time.Second)
}

// note adds a notice from Tessaly.
func (s *Session) note(text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.add(&Item{Kind: KindNotice, Text: text})
	s.flush()
}

func errText(err error) string {
	if err == nil {
		return "no session id"
	}
	t, _ := capFront(clean(err.Error()), 300)
	return t
}

// handle deals with one request or notification from the agent.
func (s *Session) handle(m message) {
	s.mu.Lock()
	s.lastOutput = time.Now()
	s.mu.Unlock()

	switch m.Method {
	case "session/update":
		var p struct {
			Update json.RawMessage `json:"update"`
		}
		if json.Unmarshal(m.Params, &p) == nil {
			s.apply(p.Update)
		}
	case "session/request_permission":
		if len(m.ID) > 0 {
			s.askPermission(m)
		}
	default:
		// Tessaly offers no file system or terminal methods, so an agent
		// cannot use the daemon to reach past its own rights.
		if len(m.ID) > 0 {
			_ = s.rpc.reply(m.ID, nil, &rpcError{Code: codeMethodNotFound, Message: "Tessaly does not offer " + m.Method})
		}
	}
}

// apply turns one session/update into items.
func (s *Session) apply(raw json.RawMessage) {
	var u sessionUpdate
	if json.Unmarshal(raw, &u) != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if u.SessionUpdate == "available_commands_update" {
		s.state.Commands = commands(u)
		s.broadcastState()
		return
	}
	if s.loading {
		return // A reopened session replays history Tessaly already has.
	}
	switch u.SessionUpdate {
	case "agent_message_chunk", "agent_thought_chunk":
		kind := KindAgent
		if u.SessionUpdate == "agent_thought_chunk" {
			kind = KindThought
		}
		text := clean(blockText(u.Content))
		if text == "" {
			return
		}
		if it := s.stream; it != nil && it.Kind == kind {
			if it.Cut {
				return
			}
			room := MaxText - len(it.Text)
			if len(text) > room {
				text, _ = capFront(text, max(room, 0))
				it.Cut = true
			}
			it.Text += text
			s.dirty[it.ID] = true
			s.send(update{Type: "append", ID: it.ID, Text: text})
			if it.Cut {
				s.publish(it)
			}
			return
		}
		it := &Item{Kind: kind}
		it.Text, it.Cut = capFront(text, MaxText)
		s.add(it)
		s.stream = it
	case "tool_call", "tool_call_update":
		var tc toolCall
		if json.Unmarshal(raw, &tc) != nil || tc.ToolCallID == "" {
			return
		}
		id, _ := capFront(tc.ToolCallID, 128)
		id = s.prefix + "t-" + id
		it := s.index[id]
		if it == nil {
			it = &Item{ID: id, Kind: KindTool, Tool: &Tool{Kind: "other", Status: "pending"}}
			applyTool(it.Tool, tc, s.opts.Dir)
			s.add(it)
			s.stream = nil
			return
		}
		if it.Tool == nil {
			return
		}
		applyTool(it.Tool, tc, s.opts.Dir)
		s.publish(it)
	case "plan":
		entries := make([]PlanEntry, 0, min(len(u.Entries), maxPlan))
		for _, e := range u.Entries {
			if len(entries) == maxPlan {
				break
			}
			text, _ := capFront(clean(e.Content), maxTitle)
			status, _ := capFront(clean(e.Status), 20)
			entries = append(entries, PlanEntry{Text: text, Status: status})
		}
		if s.plan != nil {
			s.plan.Plan = entries
			s.publish(s.plan)
			return
		}
		s.plan = &Item{Kind: KindPlan, Plan: entries}
		s.add(s.plan)
		s.stream = nil
	case "current_mode_update":
		s.state.Mode, _ = capFront(clean(u.CurrentModeID), 200)
		s.broadcastState()
	}
}

// askPermission shows a permission request and waits for your answer.
func (s *Session) askPermission(m message) {
	var p struct {
		ToolCall toolCall `json:"toolCall"`
		Options  []struct {
			OptionID string `json:"optionId"`
			Name     string `json:"name"`
			Kind     string `json:"kind"`
		} `json:"options"`
	}
	if json.Unmarshal(m.Params, &p) != nil || len(p.Options) == 0 {
		_ = s.rpc.reply(m.ID, nil, &rpcError{Code: -32602, Message: "invalid permission request"})
		return
	}
	ask := &Ask{}
	var t Tool
	applyTool(&t, p.ToolCall, s.opts.Dir)
	ask.Title = t.Title
	if ask.Title == "" {
		ask.Title = "The agent asks permission"
	}
	if len(t.Paths) > 0 {
		ask.Detail = strings.Join(t.Paths, ", ")
	}
	for _, o := range p.Options {
		if len(ask.Options) == maxOpts {
			break
		}
		c := choice(o.OptionID, o.Name, "")
		kind, _ := capFront(clean(o.Kind), 20)
		ask.Options = append(ask.Options, Option{ID: c.ID, Name: c.Name, Kind: kind})
	}

	s.mu.Lock()
	it := &Item{Kind: KindAsk, Ask: ask}
	if id := autoAnswer(s.mode, t.Kind, ask.Options); id != "" {
		if err := s.rpc.reply(m.ID, map[string]any{"outcome": map[string]string{"outcome": "selected", "optionId": id}}, nil); err == nil {
			ask.Chosen, ask.Auto = id, true
			s.add(it)
			s.stream = nil
			s.flush()
			s.mu.Unlock()
			return
		}
	}
	s.add(it)
	s.stream = nil
	s.asks[it.ID] = m.ID
	s.flush()
	s.mu.Unlock()
	s.tell(Note{Approval: true, Text: "asks permission: " + ask.Title})
}

// editKinds are the tool kinds that auto-edit mode allows: reading and
// changing files, but not deleting them, running commands or fetching.
var editKinds = []string{"read", "search", "think", "edit", "move"}

// autoAnswer returns the "allow once" option to pick for a permission
// request that mode allows for a tool of kind, or "" to ask you. No mode
// ever answers a request to switch the agent's own mode, such as leaving
// plan mode, and none ever picks "always allow".
func autoAnswer(mode, kind string, options []Option) string {
	switch {
	case mode == agent.FullAccess && kind != "switch_mode":
	case mode == agent.AutoEdit && slices.Contains(editKinds, kind):
	default:
		return ""
	}
	for _, o := range options {
		if o.Kind == "allow_once" {
			return o.ID
		}
	}
	return ""
}

// SetPermissionMode changes which permission requests are answered for
// you, from the next request on.
func (s *Session) SetPermissionMode(mode string) {
	s.mu.Lock()
	s.mode = mode
	s.mu.Unlock()
}

// Send sends a message, which starts a turn.
func (s *Session) Send(text string) error {
	if strings.TrimSpace(text) == "" || len(text) > MaxMessage || strings.ContainsRune(text, 0) {
		return ErrBadMessage
	}
	s.mu.Lock()
	switch {
	case !s.state.Running:
		s.mu.Unlock()
		return errClosed
	case !s.state.Ready:
		s.mu.Unlock()
		return ErrNotReady
	case s.state.Working:
		s.mu.Unlock()
		return ErrBusy
	}
	s.state.Working = true
	s.stream, s.plan = nil, nil
	s.add(&Item{Kind: KindUser, Text: clean(text)})
	s.flush()
	s.broadcastState()
	id := s.sessionID
	s.mu.Unlock()

	go s.turn(id, text)
	return nil
}

// turn sends the prompt and waits for the turn to end.
func (s *Session) turn(id, text string) {
	var res struct {
		StopReason string `json:"stopReason"`
	}
	err := s.rpc.call(context.Background(), "session/prompt", map[string]any{
		"sessionId": id,
		"prompt":    []contentBlock{{Type: "text", Text: text}},
	}, &res)

	s.mu.Lock()
	s.state.Working = false
	s.stream = nil
	running := s.state.Running
	switch {
	case errors.Is(err, errClosed):
	case err != nil:
		s.add(&Item{Kind: KindNotice, Text: "The agent stopped with an error: " + errText(err)})
	case res.StopReason == "max_tokens":
		s.add(&Item{Kind: KindNotice, Text: "The agent hit its output limit. Send continue to carry on."})
	case res.StopReason == "max_turn_requests":
		s.add(&Item{Kind: KindNotice, Text: "The agent hit its limit of steps for one turn. Send continue to carry on."})
	case res.StopReason == "refusal":
		s.add(&Item{Kind: KindNotice, Text: "The agent refused to go on."})
	case res.StopReason == "cancelled":
		s.add(&Item{Kind: KindNotice, Text: "You stopped this turn."})
	}
	s.flush()
	s.broadcastState()
	s.mu.Unlock()
	if running && !errors.Is(err, errClosed) {
		s.tell(Note{Text: "finished its turn and waits for you"})
	}
}

// Cancel stops the current turn. Open permission requests count as
// cancelled, as ACP requires.
func (s *Session) Cancel() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.state.Working {
		return nil
	}
	for id, rpcID := range s.asks {
		_ = s.rpc.reply(rpcID, map[string]any{"outcome": map[string]string{"outcome": "cancelled"}}, nil)
		delete(s.asks, id)
		if it := s.index[id]; it != nil {
			it.Ask.Chosen = "cancelled"
			s.publish(it)
		}
	}
	return s.rpc.notify("session/cancel", map[string]string{"sessionId": s.sessionID})
}

// Answer answers a permission request. fresh says the caller checked a
// fresh passkey, which an "always allow" answer needs.
func (s *Session) Answer(askID, optionID string, fresh bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rpcID, ok := s.asks[askID]
	it := s.index[askID]
	if !ok || it == nil || it.Ask == nil {
		return ErrNoSuchAsk
	}
	i := slices.IndexFunc(it.Ask.Options, func(o Option) bool { return o.ID == optionID })
	if i < 0 {
		return ErrNoSuchItem
	}
	if it.Ask.Options[i].Kind == "allow_always" && !fresh {
		return ErrNeedsFresh
	}
	if err := s.rpc.reply(rpcID, map[string]any{"outcome": map[string]string{"outcome": "selected", "optionId": optionID}}, nil); err != nil {
		return err
	}
	delete(s.asks, askID)
	it.Ask.Chosen = optionID
	s.publish(it)
	s.flush()
	return nil
}

// AlwaysAllows reports whether optionID of askID is an "always allow"
// answer, so the API knows to ask for a fresh passkey check.
func (s *Session) AlwaysAllows(askID, optionID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	it := s.index[askID]
	if it == nil || it.Ask == nil {
		return false
	}
	for _, o := range it.Ask.Options {
		if o.ID == optionID {
			return o.Kind == "allow_always"
		}
	}
	return false
}

// SetMode switches to a mode the agent offers, such as one that asks
// before every change.
func (s *Session) SetMode(id string) error {
	return s.set(id, "session/set_mode", "modeId", func(st *State) ([]Choice, *string) { return st.Modes, &st.Mode })
}

// SetModel switches to a model the agent offers.
func (s *Session) SetModel(id string) error {
	return s.set(id, "session/set_model", "modelId", func(st *State) ([]Choice, *string) { return st.Models, &st.Model })
}

func (s *Session) set(id, method, field string, pick func(*State) ([]Choice, *string)) error {
	s.mu.Lock()
	list, _ := pick(&s.state)
	if !slices.ContainsFunc(list, func(c Choice) bool { return c.ID == id }) {
		s.mu.Unlock()
		return ErrNoSuchItem
	}
	sid := s.sessionID
	s.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	if err := s.rpc.call(ctx, method, map[string]string{"sessionId": sid, field: id}, nil); err != nil {
		return fmt.Errorf("the agent refused the change: %s", errText(err))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, cur := pick(&s.state)
	*cur = id
	s.broadcastState()
	return nil
}

// Subscribe returns the chat so far as JSON updates, and a channel of new
// ones. The channel closes when the agent exits, when cancel is called, or
// when the subscriber falls too far behind.
func (s *Session) Subscribe() (snapshot [][]byte, updates <-chan []byte, cancel func()) {
	ch := make(chan []byte, subBuffer)
	s.mu.Lock()
	defer s.mu.Unlock()
	snapshot = Snapshot(s.state, s.items)
	if !s.state.Running {
		close(ch)
		return snapshot, ch, func() {}
	}
	s.subs[ch] = struct{}{}
	return snapshot, ch, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if _, ok := s.subs[ch]; ok {
			close(ch)
			delete(s.subs, ch)
		}
	}
}

// Snapshot encodes a state and items as the updates a subscriber gets
// first.
func Snapshot(st State, items []*Item) [][]byte {
	out := make([][]byte, 0, len(items)+1)
	out = append(out, encode(update{Type: "state", State: &st}))
	for _, it := range items {
		out = append(out, encode(update{Type: "item", Item: it}))
	}
	return out
}

func encode(u update) []byte {
	b, _ := json.Marshal(u)
	return b
}

// Waiting reports whether the agent waits for you: its turn ended, or it
// asks permission.
func (s *Session) Waiting() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.Running && s.state.Ready && (!s.state.Working || len(s.asks) > 0)
}

// Approval reports whether the agent waits for a permission answer.
func (s *Session) Approval() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.asks) > 0
}

// LastOutput returns when the agent last sent anything.
func (s *Session) LastOutput() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastOutput
}

// Done closes once the agent has exited and the chat log is saved.
func (s *Session) Done() <-chan struct{} { return s.done }

// ExitCode returns the exit code once Done is closed: -1 if a signal ended
// the agent.
func (s *Session) ExitCode() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.exitCode
}

// Pid returns the agent's process ID, which also leads its process group.
func (s *Session) Pid() int { return s.cmd.Process.Pid }

// Stop closes the agent's input and sends SIGTERM to its process group,
// then SIGKILL after grace or when ctx ends. It returns once it exited.
func (s *Session) Stop(ctx context.Context, grace time.Duration) {
	select {
	case <-s.done:
		return // Never signal a process group that may have been reused.
	default:
	}
	_ = s.stdin.Close()
	pgid := s.cmd.Process.Pid
	_ = syscall.Kill(-pgid, syscall.SIGTERM)
	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case <-s.done:
		return
	case <-timer.C:
	case <-ctx.Done():
	}
	_ = syscall.Kill(-pgid, syscall.SIGKILL)
	<-s.done
}

// tell passes a note to the caller.
func (s *Session) tell(n Note) {
	if s.opts.Notify != nil {
		s.opts.Notify(n)
	}
}

// The helpers below need s.mu held.

// add appends a new item, giving it an id and a time, and publishes it.
func (s *Session) add(it *Item) {
	if it.ID == "" {
		s.seq++
		it.ID = s.prefix + strconv.Itoa(s.seq)
	}
	it.Time = time.Now().UTC().Truncate(time.Second)
	s.items = append(s.items, it)
	s.index[it.ID] = it
	if len(s.items) > maxMemory {
		old := s.items[0]
		if _, open := s.asks[old.ID]; !open && old != s.stream && old != s.plan {
			delete(s.index, old.ID)
			s.items = s.items[1:]
		}
	}
	s.publish(it)
}

// publish marks it for the log and sends it to subscribers.
func (s *Session) publish(it *Item) {
	s.dirty[it.ID] = true
	s.send(update{Type: "item", Item: it})
}

func (s *Session) broadcastState() {
	st := s.state
	s.send(update{Type: "state", State: &st})
}

func (s *Session) send(u update) {
	if len(s.subs) == 0 {
		return
	}
	b := encode(u)
	for ch := range s.subs {
		select {
		case ch <- b:
		default:
			close(ch)
			delete(s.subs, ch)
		}
	}
}

// flush writes changed items to the log, in chat order.
func (s *Session) flush() {
	if len(s.dirty) == 0 {
		return
	}
	for _, it := range s.items {
		if s.dirty[it.ID] {
			s.log.writeItem(it)
		}
	}
	clear(s.dirty)
}

// tailBuffer keeps the end of the agent's error output, to explain a crash.
type tailBuffer struct {
	mu  sync.Mutex
	buf []byte
	max int
}

func (t *tailBuffer) Write(b []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, b...)
	if over := len(t.buf) - t.max; over > 0 {
		t.buf = t.buf[over:]
	}
	return len(b), nil
}

// lastLine returns the last non-blank line, cleaned and cut to 300 bytes.
func (t *tailBuffer) lastLine() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	lines := bytes.Split(bytes.TrimSpace(t.buf), []byte("\n"))
	line := strings.TrimSpace(clean(string(lines[len(lines)-1])))
	line, _ = capFront(line, 300)
	return line
}
