// SPDX-License-Identifier: Apache-2.0

package hooks

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tessaly-dev/tessaly/internal/events"
	"github.com/tessaly-dev/tessaly/internal/store"
)

func setup(t *testing.T) (*Receiver, *store.Store, int64) {
	t.Helper()
	ctx := context.Background()
	s, err := store.Open(ctx, filepath.Join(t.TempDir(), "tessaly.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	repo, err := s.AddRepo(ctx, "app", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ws := store.Workspace{RepoID: repo.ID, Slug: "a", Branch: "tess/a", Base: "x", Path: "/w/a", State: "running"}
	if err := s.AddWorkspace(ctx, &ws); err != nil {
		t.Fatal(err)
	}
	return New(events.New(s)), s, ws.ID
}

func hookJSON(t *testing.T, v map[string]any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestHandleLogsToolCallsAndTurns(t *testing.T) {
	r, s, ws := setup(t)
	ctx := context.Background()
	token, done := r.Register(ws, "claude")

	calls := []struct {
		hook map[string]any
		want string
	}{
		{map[string]any{"hook_event_name": "PostToolUse", "tool_name": "Bash", "tool_input": map[string]any{"command": "go test ./...\necho more"}, "cwd": "/w/a"}, "Ran go test ./..."},
		{map[string]any{"hook_event_name": "PostToolUse", "tool_name": "Edit", "tool_input": map[string]any{"file_path": "/w/a/internal/x.go"}, "cwd": "/w/a"}, "Edited internal/x.go"},
		{map[string]any{"hook_event_name": "PostToolUse", "tool_name": "Read", "tool_input": map[string]any{"file_path": "/etc/hosts"}, "cwd": "/w/a"}, "Read /etc/hosts"},
		{map[string]any{"hook_event_name": "PostToolUse", "tool_name": "mcp__x__y"}, "Used mcp__x__y"},
		{map[string]any{"hook_event_name": "Stop"}, "claude finished its turn"},
	}
	for _, c := range calls {
		if err := r.Handle(ctx, Message{Token: token, Hook: hookJSON(t, c.hook)}); err != nil {
			t.Fatal(err)
		}
	}
	// Hooks Tessaly does not log add nothing.
	if err := r.Handle(ctx, Message{Token: token, Hook: hookJSON(t, map[string]any{"hook_event_name": "PreToolUse", "tool_name": "Bash"})}); err != nil {
		t.Fatal(err)
	}

	list, _ := s.ActivityLog(ctx, ws, 0, 10)
	if len(list) != len(calls) {
		t.Fatalf("got %d entries, want %d: %+v", len(list), len(calls), list)
	}
	for i, c := range calls {
		got := list[len(list)-1-i]
		if got.Summary != c.want || got.Data["source"] != "agent" {
			t.Errorf("entry %d = %q %v, want %q from the agent", i, got.Summary, got.Data, c.want)
		}
	}
	if list[0].Kind != string(events.AgentTurnEnded) || list[1].Kind != string(events.AgentTool) {
		t.Errorf("kinds = %s, %s", list[0].Kind, list[1].Kind)
	}

	// Once the run ends, its secret stops working.
	done()
	err := r.Handle(ctx, Message{Token: token, Hook: hookJSON(t, calls[0].hook)})
	if !errors.Is(err, ErrUnknownRun) {
		t.Errorf("after done = %v, want ErrUnknownRun", err)
	}
	if err := r.Handle(ctx, Message{Token: "guess", Hook: hookJSON(t, calls[0].hook)}); !errors.Is(err, ErrUnknownRun) {
		t.Errorf("bad secret = %v, want ErrUnknownRun", err)
	}
}

func TestHandleRedactsAndLimitsRate(t *testing.T) {
	r, s, ws := setup(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	r.now = func() time.Time { return now }
	token, _ := r.Register(ws, "claude")
	h := hookJSON(t, map[string]any{"hook_event_name": "PostToolUse", "tool_name": "Bash", "tool_input": map[string]any{"command": "curl -H 'Authorization: Bearer abcdefghijkl1234' x"}})
	for range MaxPerMinute + 10 {
		if err := r.Handle(ctx, Message{Token: token, Hook: h}); err != nil {
			t.Fatal(err)
		}
	}
	list, _ := s.ActivityLog(ctx, ws, 0, MaxPerMinute+20)
	if len(list) != MaxPerMinute {
		t.Errorf("kept %d entries in a minute, want %d", len(list), MaxPerMinute)
	}
	if strings.Contains(list[0].Summary, "abcdefghijkl1234") {
		t.Errorf("summary not redacted: %q", list[0].Summary)
	}
	now = now.Add(time.Minute)
	_ = r.Handle(ctx, Message{Token: token, Hook: h})
	if list, _ := s.ActivityLog(ctx, ws, 0, MaxPerMinute+20); len(list) != MaxPerMinute+1 {
		t.Errorf("next minute kept %d entries, want %d", len(list), MaxPerMinute+1)
	}
}

func TestSendAndServe(t *testing.T) {
	r, s, ws := setup(t)
	ctx := t.Context()
	// Unix socket paths are short, so use /tmp, not the long test folder.
	home, err := os.MkdirTemp("/tmp", "tess")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	if err := os.MkdirAll(filepath.Dir(SocketPath(home)), 0o700); err != nil {
		t.Fatal(err)
	}
	ln, err := Listen(home)
	if err != nil {
		t.Fatal(err)
	}
	go r.Serve(ctx, ln)
	token, _ := r.Register(ws, "claude")

	// A huge tool output is cut away before sending.
	big := hookJSON(t, map[string]any{"hook_event_name": "PostToolUse", "tool_name": "Bash",
		"tool_input": map[string]any{"command": "make"}, "tool_response": strings.Repeat("x", MaxMessage)})
	if err := Send(SocketPath(home), token, big); err != nil {
		t.Fatal(err)
	}
	if err := Send(SocketPath(home), token, []byte("not json")); err == nil {
		t.Error("Send took a message that is not JSON")
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if list, _ := s.ActivityLog(ctx, ws, 0, 5); len(list) == 1 {
			if list[0].Summary != "Ran make" {
				t.Errorf("summary = %q", list[0].Summary)
			}
			return
		}
		time.Sleep(10 * time.Millisecond) // The socket is served in another goroutine.
	}
	t.Fatal("no event from the socket")
}
