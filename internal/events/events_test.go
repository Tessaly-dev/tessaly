// SPDX-License-Identifier: Apache-2.0

package events

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tessaly-dev/tessaly/internal/store"
)

func newBus(t *testing.T) (*Bus, *store.Store, int64) {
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
	ws := store.Workspace{RepoID: repo.ID, Slug: "a", Branch: "tess/a", Base: "main", Path: t.TempDir(), State: "ready"}
	if err := s.AddWorkspace(ctx, &ws); err != nil {
		t.Fatal(err)
	}
	return New(s), s, ws.ID
}

func TestEmitStoresAndRedacts(t *testing.T) {
	b, s, id := newBus(t)
	ctx := context.Background()
	b.Emit(ctx, Event{Workspace: id, Kind: AgentStarted, Summary: "started with GITHUB_TOKEN=ghp_abcdefghijklmnopqrstuvwxyz0123", Data: map[string]string{"agent": "claude"}})

	list, err := s.ActivityLog(ctx, id, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 {
		t.Fatalf("got %d entries, want 1", len(list))
	}
	got := list[0]
	if got.Kind != string(AgentStarted) || got.Data["agent"] != "claude" {
		t.Errorf("entry = %+v", got)
	}
	if strings.Contains(got.Summary, "ghp_") || !strings.Contains(got.Summary, redacted) {
		t.Errorf("summary not redacted: %q", got.Summary)
	}
}

func TestEmitCutsLongText(t *testing.T) {
	b, s, id := newBus(t)
	ctx := context.Background()
	b.Emit(ctx, Event{Workspace: id, Kind: AgentExited, Summary: strings.Repeat("é", MaxText)})
	list, _ := s.ActivityLog(ctx, id, 0, 1)
	if n := len(list[0].Summary); n > MaxText+len("…") {
		t.Errorf("summary is %d bytes, want at most %d", n, MaxText+len("…"))
	}
}

func TestSubscribersGetEvents(t *testing.T) {
	b, _, id := newBus(t)
	ch, stop := b.Subscribe()
	b.Emit(context.Background(), Event{Workspace: id, Kind: AgentWaiting})
	select {
	case e := <-ch:
		if e.Kind != AgentWaiting || e.Workspace != id {
			t.Errorf("got %+v", e)
		}
	case <-time.After(time.Second):
		t.Fatal("no event")
	}
	stop()
	stop() // Safe to call twice.
	b.Emit(context.Background(), Event{Workspace: id, Kind: AgentExited})
	select {
	case e := <-ch:
		t.Errorf("got %+v after stop", e)
	default:
	}
}

func TestSlowSubscriberDoesNotBlock(t *testing.T) {
	b, _, id := newBus(t)
	_, stop := b.Subscribe()
	defer stop()
	done := make(chan struct{})
	go func() {
		for range subBuffer + 5 {
			b.Emit(context.Background(), Event{Workspace: id, Kind: AgentWaiting})
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Emit blocked on a full subscriber")
	}
}

func TestNilBusDropsEvents(t *testing.T) {
	var b *Bus
	b.Emit(context.Background(), Event{Kind: AgentStarted})
}

func TestRedact(t *testing.T) {
	secrets := []string{
		"ghp_abcdefghijklmnopqrstuvwxyz0123",
		"github_pat_11ABCDEFG0123456789_abcdefghijklmnop",
		"glpat-abcdefghijklmnopqrstu",
		"sk-ant-api03-abcdefghijklmnopqrstuvwxyz",
		"xoxb-123456789012-abcdefghij",
		"AKIAABCDEFGHIJKLMNOP",
		"AIzaSyA1234567890abcdefghijklmnopqrstuv",
		"eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0THsR8U",
		"Bearer abc.def-ghi_jkl",
		"https://user:hunter22@example.com/x",
		"PASSWORD=hunter22",
		"api_key: \"abc def\"",
		"DB_SECRET='s3cr3t'",
		"-----BEGIN OPENSSH PRIVATE KEY-----\nabc\n-----END OPENSSH PRIVATE KEY-----",
	}
	for _, s := range secrets {
		got := Redact("x " + s + " y")
		if !strings.Contains(got, redacted) {
			t.Errorf("Redact(%q) = %q, found no secret", s, got)
		}
		for _, part := range []string{"hunter22", "s3cr3t", "abc def", "abcdefghij"} {
			if strings.Contains(s, part) && strings.Contains(got, part) {
				t.Errorf("Redact(%q) = %q, still holds %q", s, got, part)
			}
		}
	}

	plain := []string{"agent exited with code 0", "3 files changed", "author: Jon", "https://github.com/a/b/pull/1", "tokens used: 1200"}
	for _, s := range plain {
		if got := Redact(s); got != s {
			t.Errorf("Redact(%q) = %q, want it unchanged", s, got)
		}
	}
}

// TestKindsHaveLabels checks that the UI has a label for every kind, so a
// new kind cannot ship without one.
func TestKindsHaveLabels(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "web", "src", "activityApi.ts"))
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range Kinds {
		if !strings.Contains(string(src), `"`+string(k)+`"`) {
			t.Errorf("web/src/activityApi.ts has no label for %q", k)
		}
	}
}
