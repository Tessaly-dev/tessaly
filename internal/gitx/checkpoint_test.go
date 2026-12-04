// SPDX-License-Identifier: Apache-2.0

package gitx

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path) // #nosec G304 -- test file.
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestSnapshotKeepsWorkTreeAndSkipsIgnored(t *testing.T) {
	ctx := context.Background()
	repo, base := diffRepo(t)
	write(t, filepath.Join(repo, ".gitignore"), ".env\n")
	write(t, filepath.Join(repo, ".env"), "TOKEN=secret\n")
	write(t, filepath.Join(repo, "keep.txt"), "one\ntwo\n")
	write(t, filepath.Join(repo, "new.txt"), "new\n")
	gitIn(t, repo, "add", "keep.txt") // A staged edit.
	statusBefore := gitOut(t, repo, "status", "--porcelain")

	commit, tree, err := Snapshot(ctx, repo, "turn 1")
	if err != nil {
		t.Fatal(err)
	}
	if commit == "" || tree == "" {
		t.Fatal("empty commit or tree")
	}
	if err := Keep(ctx, repo, CheckpointRefPrefix+"1/"+commit, commit); err != nil {
		t.Fatal(err)
	}
	if got := gitOut(t, repo, "rev-parse", CheckpointRefPrefix+"1/"+commit); got != commit {
		t.Errorf("ref = %s, want %s", got, commit)
	}
	if got := gitOut(t, repo, "rev-parse", commit+"^"); got != base {
		t.Errorf("parent = %s, want HEAD %s", got, base)
	}
	files := gitOut(t, repo, "ls-tree", "-r", "--name-only", commit)
	if !strings.Contains(files, "new.txt") || !strings.Contains(files, ".gitignore") {
		t.Errorf("snapshot misses files: %q", files)
	}
	if strings.Contains("\n"+files+"\n", "\n.env\n") {
		t.Errorf("snapshot holds ignored .env: %q", files)
	}
	if got := gitOut(t, repo, "show", commit+":keep.txt"); got != "one\ntwo" {
		t.Errorf("keep.txt in snapshot = %q", got)
	}

	// HEAD, the index, the branch list and the stash stay as they were.
	if got := gitOut(t, repo, "status", "--porcelain"); got != statusBefore {
		t.Errorf("status changed:\n%s\nwant\n%s", got, statusBefore)
	}
	if got, _ := Head(ctx, repo); got != base {
		t.Errorf("HEAD moved to %s", got)
	}
	if got := gitOut(t, repo, "stash", "list"); got != "" {
		t.Errorf("stash = %q", got)
	}
}

func TestKeepRefusesOtherRefs(t *testing.T) {
	repo, _ := diffRepo(t)
	head, _ := Head(context.Background(), repo)
	if err := Keep(context.Background(), repo, "refs/heads/main", head); err == nil {
		t.Fatal("Keep wrote a branch")
	}
	if err := DeleteRef(context.Background(), repo, "refs/heads/main"); err == nil {
		t.Fatal("DeleteRef deleted a branch")
	}
}

func TestSnapshotSkipsBigNewFiles(t *testing.T) {
	repo, _ := diffRepo(t)
	f, err := os.Create(filepath.Join(repo, "big.bin")) // #nosec G304 -- test file.
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(MaxSnapshotFile + 1); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	commit, _, err := Snapshot(context.Background(), repo, "x")
	if err != nil {
		t.Fatal(err)
	}
	if files := gitOut(t, repo, "ls-tree", "-r", "--name-only", commit); strings.Contains(files, "big.bin") {
		t.Errorf("snapshot holds big.bin: %q", files)
	}
}

func TestRestoreRollsBackAndCanBeUndone(t *testing.T) {
	ctx := context.Background()
	repo, base := diffRepo(t)
	write(t, filepath.Join(repo, ".gitignore"), ".env\n")
	write(t, filepath.Join(repo, ".env"), "TOKEN=secret\n")
	first, _, err := Snapshot(ctx, repo, "turn 1")
	if err != nil {
		t.Fatal(err)
	}

	// The agent edits, adds and deletes files, and commits some of it.
	write(t, filepath.Join(repo, "keep.txt"), "changed\n")
	write(t, filepath.Join(repo, "added.txt"), "added\n")
	gitIn(t, repo, "add", ".")
	gitIn(t, repo, "commit", "-q", "-m", "agent work")
	write(t, filepath.Join(repo, "later.txt"), "later\n")
	write(t, filepath.Join(repo, ".env"), "TOKEN=newer\n")

	now, nowTree, err := Snapshot(ctx, repo, "before restore")
	if err != nil {
		t.Fatal(err)
	}
	files, _, _, err := DiffStat(ctx, repo, first, now)
	if err != nil || files != 3 {
		t.Errorf("DiffStat = %d files, %v; want 3", files, err)
	}

	if err := Restore(ctx, repo, now, first); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(repo, "keep.txt")); got != "one\n" {
		t.Errorf("keep.txt = %q, want the old text", got)
	}
	for _, gone := range []string{"added.txt", "later.txt"} {
		if _, err := os.Stat(filepath.Join(repo, gone)); !os.IsNotExist(err) {
			t.Errorf("%s still exists", gone)
		}
	}
	if got := read(t, filepath.Join(repo, ".env")); got != "TOKEN=newer\n" {
		t.Errorf("ignored .env = %q, want it untouched", got)
	}
	// History is kept: the branch still has the agent's commit.
	if got, _ := Head(ctx, repo); got == base {
		t.Error("restore moved HEAD back")
	}

	// Undo: restore the snapshot taken just before.
	back, _, err := Snapshot(ctx, repo, "before restore")
	if err != nil {
		t.Fatal(err)
	}
	if err := Restore(ctx, repo, back, now); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(repo, "later.txt")); got != "later\n" {
		t.Errorf("later.txt = %q after undo", got)
	}
	_, againTree, err := Snapshot(ctx, repo, "check")
	if err != nil || againTree != nowTree {
		t.Errorf("tree after undo = %s, %v; want %s", againTree, err, nowTree)
	}
}

func TestRestoreRejectsBadInput(t *testing.T) {
	repo, base := diffRepo(t)
	if err := Restore(context.Background(), repo, base, "HEAD; rm -rf /"); err == nil {
		t.Fatal("Restore took a non-hash")
	}
}
