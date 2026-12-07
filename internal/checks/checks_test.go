// SPDX-License-Identifier: Apache-2.0

package checks

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/tessaly-dev/tessaly/internal/events"
	"github.com/tessaly-dev/tessaly/internal/forge"
	"github.com/tessaly-dev/tessaly/internal/store"
)

type fakeForge struct {
	mu     sync.Mutex
	checks []forge.Check
	state  string
	err    error
	asked  []string
}

func (f *fakeForge) OpenChange(context.Context, string, string, string, string, string) (string, error) {
	return "", errors.New("not used")
}

func (f *fakeForge) ChangeStatus(_ context.Context, _, prURL string) (forge.ChangeStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, prURL)
	state := f.state
	if state == "" {
		state = "open"
	}
	return forge.ChangeStatus{State: state, Mergeable: "yes", Checks: f.checks}, f.err
}

func TestSummarize(t *testing.T) {
	c := func(buckets ...string) []forge.Check {
		var list []forge.Check
		for _, b := range buckets {
			list = append(list, forge.Check{Name: b, Bucket: b})
		}
		return list
	}
	tests := []struct {
		list []forge.Check
		want string
	}{
		{nil, "none"},
		{c("pass", "skipping"), "pass"},
		{c("pass", "pending"), "pending"},
		{c("pending", "fail"), "fail"},
		{c("pass", "cancel"), "fail"},
	}
	for _, tt := range tests {
		if got := Summarize(tt.list); got != tt.want {
			t.Errorf("Summarize(%v) = %q, want %q", tt.list, got, tt.want)
		}
	}
}

func TestUpdate(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(ctx, filepath.Join(t.TempDir(), "tessaly.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	repo, err := s.AddRepo(ctx, "app", "/src/app")
	if err != nil {
		t.Fatal(err)
	}
	add := func(slug, state, pr string) store.Workspace {
		ws := store.Workspace{RepoID: repo.ID, Slug: slug, Branch: "tess/" + slug, Base: "b", Path: "/w/" + slug, State: state}
		if err := s.AddWorkspace(ctx, &ws); err != nil {
			t.Fatal(err)
		}
		if pr != "" {
			if err := s.SetWorkspacePR(ctx, ws.ID, pr); err != nil {
				t.Fatal(err)
			}
		}
		return ws
	}
	withPR := add("fix", "exited", "https://github.com/a/b/pull/1")
	noPR := add("other", "exited", "")
	archived := add("old", "archived", "https://github.com/a/b/pull/2")

	f := &fakeForge{checks: []forge.Check{{Name: "CI", Bucket: "fail"}}}
	w := New(s, f, time.Hour)
	w.Update(ctx)

	if got, ok := w.Get(withPR.ID); !ok || got.State != "fail" || len(got.Checks) != 1 || got.PRState != "open" || got.Mergeable != "yes" {
		t.Errorf("Get(with PR) = %+v, %v", got, ok)
	}
	for _, id := range []int64{noPR.ID, archived.ID} {
		if _, ok := w.Get(id); ok {
			t.Errorf("Get(%d) found a status, want none", id)
		}
	}
	if len(f.asked) != 1 {
		t.Errorf("asked %v, want only the one open pull request", f.asked)
	}

	// A failed update keeps the last checks and records the error.
	f.err = errors.New("gh pr view: offline")
	w.Update(ctx)
	if got, _ := w.Get(withPR.ID); got.State != "fail" || got.Error != "gh pr view: offline" {
		t.Errorf("after error = %+v", got)
	}

	// An archived workspace is forgotten.
	if err := s.SetWorkspaceState(ctx, withPR.ID, "archived", ""); err != nil {
		t.Fatal(err)
	}
	w.Update(ctx)
	if _, ok := w.Get(withPR.ID); ok {
		t.Error("archived workspace still has a status")
	}
}

func TestPollsLessOnceSettled(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(ctx, filepath.Join(t.TempDir(), "tessaly.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	repo, err := s.AddRepo(ctx, "app", "/src/app")
	if err != nil {
		t.Fatal(err)
	}
	ws := store.Workspace{RepoID: repo.ID, Slug: "fix", Branch: "tess/fix", Base: "b", Path: "/w/fix", State: "exited"}
	if err := s.AddWorkspace(ctx, &ws); err != nil {
		t.Fatal(err)
	}
	if err := s.SetWorkspacePR(ctx, ws.ID, "https://github.com/a/b/pull/1"); err != nil {
		t.Fatal(err)
	}

	f := &fakeForge{checks: []forge.Check{{Name: "CI", Bucket: "pending"}}}
	w := New(s, f, time.Minute)
	now := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	w.now = func() time.Time { return now }
	asked := func() int {
		f.mu.Lock()
		defer f.mu.Unlock()
		return len(f.asked)
	}
	// tick moves the clock on by d and runs one timed round.
	tick := func(d time.Duration) {
		now = now.Add(d)
		w.update(ctx, false)
	}

	tick(0)
	if asked() != 1 {
		t.Fatalf("first round asked %d times, want 1", asked())
	}
	tick(30 * time.Second)
	if asked() != 1 {
		t.Errorf("not due yet: asked %d times, want 1", asked())
	}
	// While a check runs, every minute.
	tick(30 * time.Second)
	if asked() != 2 {
		t.Errorf("pending: asked %d times, want 2", asked())
	}

	// Once checks settle, every 5 minutes.
	f.checks = []forge.Check{{Name: "CI", Bucket: "pass"}}
	tick(time.Minute)
	tick(4 * time.Minute)
	if asked() != 3 {
		t.Errorf("settled, after 4 minutes: asked %d times, want 3", asked())
	}
	tick(time.Minute)
	if asked() != 4 {
		t.Errorf("settled, after 5 minutes: asked %d times, want 4", asked())
	}

	// A merged pull request is not asked about again, except on Update.
	f.state = "merged"
	tick(5 * time.Minute)
	tick(24 * time.Hour)
	if got, _ := w.Get(ws.ID); got.PRState != "merged" || asked() != 5 {
		t.Errorf("merged: %+v, asked %d times, want 5", got, asked())
	}
	w.Update(ctx)
	if asked() != 6 {
		t.Errorf("Update after merge: asked %d times, want 6", asked())
	}

	// A new pull request URL is asked about at once.
	if err := s.SetWorkspacePR(ctx, ws.ID, "https://github.com/a/b/pull/2"); err != nil {
		t.Fatal(err)
	}
	f.state = "open"
	tick(time.Second)
	if asked() != 7 || f.asked[6] != "https://github.com/a/b/pull/2" {
		t.Errorf("new URL: asked %v", f.asked)
	}
}

func TestRunStopsAndKicks(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	s, err := store.Open(ctx, filepath.Join(t.TempDir(), "tessaly.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	w := New(s, &fakeForge{}, time.Hour)
	done := make(chan struct{})
	go func() {
		w.Run(ctx)
		close(done)
	}()
	w.Kick()
	w.Kick() // A second kick while one waits must not block.
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop")
	}
}

func TestReportsChangesToTheActivityLog(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(ctx, filepath.Join(t.TempDir(), "tessaly.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	repo, err := s.AddRepo(ctx, "app", "/src/app")
	if err != nil {
		t.Fatal(err)
	}
	ws := store.Workspace{RepoID: repo.ID, Slug: "fix", Branch: "tess/fix", Base: "b", Path: "/w/fix", State: "exited"}
	if err := s.AddWorkspace(ctx, &ws); err != nil {
		t.Fatal(err)
	}
	if err := s.SetWorkspacePR(ctx, ws.ID, "https://github.com/a/b/pull/1"); err != nil {
		t.Fatal(err)
	}

	f := &fakeForge{checks: []forge.Check{{Name: "CI", Bucket: "pending"}}}
	w := New(s, f, time.Hour)
	w.Events = events.New(s)
	w.Update(ctx) // The first answer is not a change.
	f.checks = []forge.Check{{Name: "CI", Bucket: "pass"}}
	w.Update(ctx)
	w.Update(ctx) // No change, no entry.
	f.state = "merged"
	w.Update(ctx)

	list, err := s.ActivityLog(ctx, ws.ID, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("activity = %+v, want 2 entries", list)
	}
	if list[1].Kind != string(events.PRChecksChanged) || list[1].Summary != "Checks passed" {
		t.Errorf("older entry = %+v", list[1])
	}
	if list[0].Kind != string(events.PRStateChanged) || list[0].Summary != "The pull request is merged" {
		t.Errorf("newer entry = %+v", list[0])
	}
}
