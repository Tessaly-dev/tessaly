// SPDX-License-Identifier: Apache-2.0

package hooks

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tessaly-dev/tessaly/internal/events"
)

// transcript is a short Claude Code transcript with two turns. The second
// turn has two replies, and Claude Code writes the first reply twice.
const transcript = `{"type":"user","message":{"role":"user","content":"first task"}}
{"type":"assistant","message":{"id":"m1","model":"claude-old","usage":{"input_tokens":999,"output_tokens":999}}}
{"type":"user","message":{"role":"user","content":[{"type":"text","text":"second task"}]}}
{"type":"assistant","message":{"id":"m2","model":"claude-x","usage":{"input_tokens":10,"output_tokens":5,"cache_read_input_tokens":100,"cache_creation_input_tokens":20}}}
{"type":"assistant","message":{"id":"m2","model":"claude-x","usage":{"input_tokens":10,"output_tokens":5,"cache_read_input_tokens":100,"cache_creation_input_tokens":20}}}
{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"ok"}]}}
not json
{"type":"assistant","message":{"id":"m3","model":"claude-x","usage":{"input_tokens":1,"output_tokens":2,"cache_read_input_tokens":3,"cache_creation_input_tokens":4}}}
`

func writeTranscript(t *testing.T, dir string) string {
	t.Helper()
	path := filepath.Join(dir, "session.jsonl")
	if err := os.WriteFile(path, []byte(transcript), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestTurnUsageCountsTheLastTurnOnce(t *testing.T) {
	u, err := TurnUsage(writeTranscript(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	want := Usage{Model: "claude-x", Input: 11, Output: 7, CacheRead: 103, CacheWrite: 24}
	if u != want {
		t.Errorf("usage = %+v, want %+v", u, want)
	}
	if u.Total() != 145 {
		t.Errorf("total = %d, want 145", u.Total())
	}
}

func TestTurnUsageRefusesOtherFiles(t *testing.T) {
	dir := t.TempDir()
	if _, err := TurnUsage(filepath.Join(dir, "x.txt")); err == nil {
		t.Error("read a file that is not .jsonl")
	}
	if err := os.Mkdir(filepath.Join(dir, "d.jsonl"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := TurnUsage(filepath.Join(dir, "d.jsonl")); err == nil {
		t.Error("read a folder")
	}
}

func TestHandleAddsTurnUsage(t *testing.T) {
	r, s, ws := setup(t)
	ctx := context.Background()
	token, _ := r.Register(ws, "claude")
	stop := hookJSON(t, map[string]any{"hook_event_name": "Stop"})

	good := &Usage{Model: "claude-x", Input: 1200, Output: 300, CacheRead: 11000, CacheWrite: 0}
	if err := r.Handle(ctx, Message{Token: token, Hook: stop, Usage: good}); err != nil {
		t.Fatal(err)
	}
	// Counts that cannot be real are left out, and the turn still logs.
	bad := &Usage{Model: "x; rm -rf", Input: -1}
	if err := r.Handle(ctx, Message{Token: token, Hook: stop, Usage: bad}); err != nil {
		t.Fatal(err)
	}
	// Usage on a tool call is ignored.
	tool := hookJSON(t, map[string]any{"hook_event_name": "PostToolUse", "tool_name": "Bash"})
	if err := r.Handle(ctx, Message{Token: token, Hook: tool, Usage: good}); err != nil {
		t.Fatal(err)
	}

	list, _ := s.ActivityLog(ctx, ws, 0, 10)
	if len(list) != 3 {
		t.Fatalf("got %d entries", len(list))
	}
	turn := list[2]
	if turn.Summary != "claude finished its turn, 12.5k tokens" {
		t.Errorf("summary = %q", turn.Summary)
	}
	if turn.Data["model"] != "claude-x" || turn.Data["input_tokens"] != "1200" || turn.Data["output_tokens"] != "300" ||
		turn.Data["cache_read_tokens"] != "11000" || turn.Data["cache_write_tokens"] != "0" {
		t.Errorf("data = %v", turn.Data)
	}
	if list[1].Summary != "claude finished its turn" || list[1].Data["input_tokens"] != "" {
		t.Errorf("bad usage logged: %q %v", list[1].Summary, list[1].Data)
	}
	if list[0].Kind != string(events.AgentTool) || list[0].Data["input_tokens"] != "" {
		t.Errorf("tool call got usage: %v", list[0].Data)
	}
}

func TestSendReadsTurnUsage(t *testing.T) {
	r, s, ws := setup(t)
	ctx := t.Context()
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

	stop := hookJSON(t, map[string]any{"hook_event_name": "Stop", "transcript_path": writeTranscript(t, t.TempDir())})
	if err := Send(SocketPath(home), token, stop); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if list, _ := s.ActivityLog(ctx, ws, 0, 5); len(list) == 1 {
			if !strings.HasSuffix(list[0].Summary, ", 145 tokens") || list[0].Data["cache_read_tokens"] != "103" {
				t.Errorf("turn = %q %v", list[0].Summary, list[0].Data)
			}
			return
		}
		time.Sleep(10 * time.Millisecond) // The socket is served in another goroutine.
	}
	t.Fatal("no event from the socket")
}

func TestHandleEstimatesCost(t *testing.T) {
	r, s, ws := setup(t)
	ctx := context.Background()
	r.Estimate = func(_ context.Context, u Usage) (float64, bool) {
		switch u.Model {
		case "priced":
			return 0.4219, true
		case "cheap":
			return 0.001, true
		}
		return 0, false
	}
	token, _ := r.Register(ws, "claude")
	stop := hookJSON(t, map[string]any{"hook_event_name": "Stop"})
	for _, model := range []string{"priced", "cheap", "unknown"} {
		if err := r.Handle(ctx, Message{Token: token, Hook: stop, Usage: &Usage{Model: model, Output: 10}}); err != nil {
			t.Fatal(err)
		}
	}
	list, _ := s.ActivityLog(ctx, ws, 0, 10)
	want := []struct{ summary, cost string }{
		{"claude finished its turn, 10 tokens", ""},
		{"claude finished its turn, 10 tokens, under $0.01", "0.001000"},
		{"claude finished its turn, 10 tokens, about $0.42", "0.421900"},
	}
	for i, w := range want {
		if list[i].Summary != w.summary || list[i].Data["cost_usd"] != w.cost {
			t.Errorf("entry %d = %q %q, want %q %q", i, list[i].Summary, list[i].Data["cost_usd"], w.summary, w.cost)
		}
	}
}

func TestShortCount(t *testing.T) {
	for n, want := range map[int64]string{0: "0", 950: "950", 12_345: "12.3k", 1_234_567: "1.2M"} {
		if got := shortCount(n); got != want {
			t.Errorf("shortCount(%d) = %q, want %q", n, got, want)
		}
	}
}
