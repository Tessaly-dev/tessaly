// SPDX-License-Identifier: Apache-2.0

// Package events is Tessaly's event bus. Every feature reports what happens
// in a workspace by calling Bus.Emit. The bus removes secrets from the
// event, stores it in the activity log and hands it to every subscriber,
// such as the checkpoint taker.
//
// A new feature adds its kinds below, emits them, and gives each kind a
// label in web/src/activityApi.ts. TestKindsHaveLabels fails until it does.
package events

import (
	"context"
	"log/slog"
	"sync"
	"unicode/utf8"

	"github.com/tessaly-dev/tessaly/internal/store"
)

// Kind names what happened. It reads "<area>.<what>".
type Kind string

// The event kinds. Keep them in Kinds too.
const (
	WorkspaceCreated   Kind = "workspace.created"
	WorkspaceFailed    Kind = "workspace.failed"
	WorkspaceArchived  Kind = "workspace.archived"
	AgentStarted       Kind = "agent.started"
	AgentResumed       Kind = "agent.resumed"
	AgentWaiting       Kind = "agent.waiting"
	AgentApproval      Kind = "agent.approval"
	AgentStopped       Kind = "agent.stopped"
	AgentExited        Kind = "agent.exited"
	AgentTool          Kind = "agent.tool"
	AgentTurnEnded     Kind = "agent.turn"
	PermissionsChanged Kind = "agent.permissions"
	CheckpointTaken    Kind = "checkpoint.taken"
	CheckpointRestored Kind = "checkpoint.restored"
	PROpened           Kind = "pr.opened"
	PRPushed           Kind = "pr.pushed"
	PRChecksChanged    Kind = "pr.checks"
	PRStateChanged     Kind = "pr.state"
	PushSent           Kind = "push.sent"
	ScriptStarted      Kind = "script.started"
	ScriptExited       Kind = "script.exited"
)

// Kinds lists every kind, for the test that checks the UI labels.
var Kinds = []Kind{
	WorkspaceCreated, WorkspaceFailed, WorkspaceArchived,
	AgentStarted, AgentResumed, AgentWaiting, AgentApproval, AgentStopped, AgentExited,
	AgentTool, AgentTurnEnded, PermissionsChanged,
	CheckpointTaken, CheckpointRestored,
	PROpened, PRPushed, PRChecksChanged, PRStateChanged,
	PushSent,
	ScriptStarted, ScriptExited,
}

// Event is one thing that happened in a workspace.
type Event struct {
	Workspace int64
	Kind      Kind
	// Summary is one line for people to read.
	Summary string
	// Data holds details, such as a checkpoint ID or a file count.
	Data map[string]string
}

// MaxText is the longest a summary or data value is stored. Longer text is
// cut.
const MaxText = 1024

// subBuffer is how many events a slow subscriber may fall behind before it
// misses some.
const subBuffer = 64

// Bus stores events and hands them to subscribers. A nil *Bus drops every
// event, so tests and tools that do not care need not make one.
type Bus struct {
	store *store.Store

	mu   sync.Mutex
	subs map[chan Event]struct{}
}

// New returns a bus that stores events in s.
func New(s *store.Store) *Bus {
	return &Bus{store: s, subs: make(map[chan Event]struct{})}
}

// Emit cleans e, stores it and sends it to every subscriber. It never
// blocks on a subscriber, and a failed write is logged, not returned:
// losing a log entry must not fail the action it describes.
func (b *Bus) Emit(ctx context.Context, e Event) {
	if b == nil {
		return
	}
	e = clean(e)
	a := store.Activity{WorkspaceID: e.Workspace, Kind: string(e.Kind), Summary: e.Summary, Data: e.Data}
	// Use a context that outlives a cancelled request, so the entry is kept.
	if err := b.store.AddActivity(context.WithoutCancel(ctx), &a); err != nil {
		slog.Error("events: store", "kind", e.Kind, "workspace", e.Workspace, "err", err)
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	for ch := range b.subs {
		select {
		case ch <- e:
		default:
			slog.Warn("events: subscriber is behind, dropped an event", "kind", e.Kind)
		}
	}
}

// Subscribe returns a channel of every event emitted from now on, and a
// function that ends the subscription.
func (b *Bus) Subscribe() (<-chan Event, func()) {
	ch := make(chan Event, subBuffer)
	b.mu.Lock()
	b.subs[ch] = struct{}{}
	b.mu.Unlock()
	var once sync.Once
	return ch, func() {
		once.Do(func() {
			b.mu.Lock()
			delete(b.subs, ch)
			b.mu.Unlock()
		})
	}
}

// clean removes secrets from e's text and cuts long values.
func clean(e Event) Event {
	e.Summary = cut(Redact(e.Summary))
	if len(e.Data) > 0 {
		data := make(map[string]string, len(e.Data))
		for k, v := range e.Data {
			data[cut(k)] = cut(Redact(v))
		}
		e.Data = data
	}
	return e
}

// cut shortens s to MaxText bytes without splitting a character.
func cut(s string) string {
	if len(s) <= MaxText {
		return s
	}
	s = s[:MaxText]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s + "…"
}
