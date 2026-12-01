// SPDX-License-Identifier: Apache-2.0

package checkpoint

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tessaly-dev/tessaly/internal/events"
	"github.com/tessaly-dev/tessaly/internal/gitx"
	"github.com/tessaly-dev/tessaly/internal/store"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=T", "-c", "user.email=t@example.com"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// setup makes a repo with one commit and a workspace row that points at it.
func setup(t *testing.T) (*Taker, *store.Store, store.Workspace) {
	t.Helper()
	ctx := context.Background()
	repo := t.TempDir()
	git(t, repo, "init", "-q")
	git(t, repo, "commit", "-q", "--allow-empty", "-m", "first")
	s, err := store.Open(ctx, filepath.Join(t.TempDir(), "tessaly.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	r, err := s.AddRepo(ctx, "app", repo)
	if err != nil {
		t.Fatal(err)
	}
	ws := store.Workspace{RepoID: r.ID, Slug: "a", Branch: "main", Base: git(t, repo, "rev-parse", "HEAD"), Path: repo, State: "exited"}
	if err := s.AddWorkspace(ctx, &ws); err != nil {
		t.Fatal(err)
	}
	return New(s, events.New(s), nil), s, ws
}

func TestTakeSkipsUnchangedAndCountsChanges(t *testing.T) {
	ctx := context.Background()
	tk, s, ws := setup(t)
	if err := os.WriteFile(filepath.Join(ws.Path, "a.txt"), []byte("1\n2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	first, err := tk.Take(ctx, ws.ID, ReasonTurn)
	if err != nil {
		t.Fatal(err)
	}
	if first.Files != 1 || first.Added != 2 || Describe(first) != "1 file changed (+2 −0)" {
		t.Errorf("first = %+v, %q", first, Describe(first))
	}
	again, err := tk.Take(ctx, ws.ID, ReasonTurn)
	if err != nil || again.ID != first.ID {
		t.Errorf("second take = %+v, %v; want the same checkpoint", again, err)
	}
	list, _ := s.ActivityLog(ctx, ws.ID, 0, 10)
	if len(list) != 1 || list[0].Kind != string(events.CheckpointTaken) {
		t.Errorf("activity = %+v, want one checkpoint.taken", list)
	}
	if got := git(t, ws.Path, "for-each-ref", "--format=%(refname)", gitx.CheckpointRefPrefix); !strings.HasSuffix(got, first.Commit) {
		t.Errorf("refs = %q", got)
	}
}

func TestTakeRefusesWorkspaceWithoutWorktree(t *testing.T) {
	ctx := context.Background()
	tk, s, ws := setup(t)
	if err := s.SetWorkspaceState(ctx, ws.ID, "archived", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := tk.Take(ctx, ws.ID, ReasonTurn); err == nil {
		t.Fatal("Take on an archived workspace worked")
	}
}

func TestForgetDeletesRefsAndRows(t *testing.T) {
	ctx := context.Background()
	tk, s, ws := setup(t)
	if err := os.WriteFile(filepath.Join(ws.Path, "a.txt"), []byte("1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := tk.Take(ctx, ws.ID, ReasonTurn); err != nil {
		t.Fatal(err)
	}
	if err := tk.Forget(ctx, ws.ID); err != nil {
		t.Fatal(err)
	}
	if got := git(t, ws.Path, "for-each-ref", gitx.CheckpointRefPrefix); got != "" {
		t.Errorf("refs left: %q", got)
	}
	if list, _ := s.Checkpoints(ctx, ws.ID); len(list) != 0 {
		t.Errorf("rows left: %+v", list)
	}
}

func TestDescribe(t *testing.T) {
	for _, tc := range []struct {
		c    store.Checkpoint
		want string
	}{
		{store.Checkpoint{}, "no file changes"},
		{store.Checkpoint{Files: 1, Added: 3, Removed: 1}, "1 file changed (+3 −1)"},
		{store.Checkpoint{Files: 4, Added: 10}, "4 files changed (+10 −0)"},
	} {
		if got := Describe(tc.c); got != tc.want {
			t.Errorf("Describe(%+v) = %q, want %q", tc.c, got, tc.want)
		}
	}
}
