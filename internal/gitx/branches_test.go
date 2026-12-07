// SPDX-License-Identifier: Apache-2.0

package gitx

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// branchRepo makes a repo on main with a release branch, and a clone of it
// with origin's branches and a local "feature" branch. It returns the clone
// and the commits of main and release.
func branchRepo(t *testing.T) (clone, mainCommit, release string) {
	t.Helper()
	ctx := context.Background()
	origin, first := diffRepo(t)
	gitIn(t, origin, "branch", "-M", "main")
	gitIn(t, origin, "switch", "-q", "-c", "release")
	write(t, filepath.Join(origin, "keep.txt"), "two\n")
	gitIn(t, origin, "commit", "-q", "-am", "second")
	release, err := Head(ctx, origin)
	if err != nil {
		t.Fatal(err)
	}
	gitIn(t, origin, "switch", "-q", "main")

	clone = filepath.Join(t.TempDir(), "clone")
	gitIn(t, origin, "clone", "-q", origin, clone)
	gitIn(t, clone, "branch", "feature")
	return clone, first, release
}

func TestBranches(t *testing.T) {
	clone, _, _ := branchRepo(t)
	current, list, err := Branches(context.Background(), clone)
	if err != nil {
		t.Fatal(err)
	}
	if current != "main" {
		t.Errorf("current = %q, want main", current)
	}
	want := []Branch{{Name: "feature"}, {Name: "main"}, {Name: "origin/main", Remote: true}, {Name: "origin/release", Remote: true}}
	if !reflect.DeepEqual(list, want) {
		t.Errorf("branches = %+v, want %+v", list, want)
	}
}

func TestBranchCommit(t *testing.T) {
	ctx := context.Background()
	clone, first, release := branchRepo(t)
	for _, tc := range []struct {
		name, commit string
		remote       bool
	}{
		{"main", first, false},
		{"feature", first, false},
		{"origin/release", release, true},
	} {
		commit, remote, err := BranchCommit(ctx, clone, tc.name)
		if err != nil || commit != tc.commit || remote != tc.remote {
			t.Errorf("BranchCommit(%q) = %q, %v, %v; want %q, %v", tc.name, commit, remote, err, tc.commit, tc.remote)
		}
	}
	// Only listed names work, so nothing can be read as an option or a
	// revision expression.
	for _, bad := range []string{"", "release", "HEAD", "main~1", "--output=/tmp/x", "refs/heads/main", "origin/HEAD", "main^{tree}"} {
		if _, _, err := BranchCommit(ctx, clone, bad); !errors.Is(err, ErrNoBranch) {
			t.Errorf("BranchCommit(%q) err = %v, want ErrNoBranch", bad, err)
		}
	}
}

func TestBranchCommitPrefersLocal(t *testing.T) {
	ctx := context.Background()
	clone, first, _ := branchRepo(t)
	// A local branch named like a remote-tracking one wins.
	gitIn(t, clone, "branch", "origin/release", first)
	commit, remote, err := BranchCommit(ctx, clone, "origin/release")
	if err != nil || commit != first || remote {
		t.Errorf("BranchCommit = %q, %v, %v; want local %q", commit, remote, err, first)
	}
}

func TestBranchesDetachedHead(t *testing.T) {
	clone, first, _ := branchRepo(t)
	gitIn(t, clone, "switch", "-q", "--detach", first)
	current, list, err := Branches(context.Background(), clone)
	if err != nil || current != "" || len(list) == 0 {
		t.Errorf("Branches = %q, %d branches, %v; want no current branch", current, len(list), err)
	}
}

func TestTargetBranch(t *testing.T) {
	for _, tc := range []struct {
		base   string
		remote bool
		want   string
	}{
		{"", false, ""},
		{"main", false, "main"},
		{"origin/release/1.0", true, "release/1.0"},
		{"upstream/main", true, ""},
		{"origin", true, ""},
	} {
		if got := TargetBranch(tc.base, tc.remote, "origin"); got != tc.want {
			t.Errorf("TargetBranch(%q, %v) = %q, want %q", tc.base, tc.remote, got, tc.want)
		}
	}
}

func TestCheckBranchName(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	for name, ok := range map[string]bool{"main": true, "fix/login": true, "": false, "-b": false, "a..b": false, "a b": false, "x.lock": false} {
		if err := CheckBranchName(ctx, dir, name); (err == nil) != ok {
			t.Errorf("CheckBranchName(%q) = %v, want ok %v", name, err, ok)
		}
	}
}

// pullRepo makes an origin with a pull request ref, as GitHub keeps one,
// and a clone of it. It returns the clone, origin and the pull request's
// head commit.
func pullRepo(t *testing.T) (clone, origin, head string) {
	t.Helper()
	origin, _ = diffRepo(t)
	gitIn(t, origin, "switch", "-q", "-c", "feature")
	gitIn(t, origin, "commit", "-q", "--allow-empty", "-m", "feature")
	head, err := Head(context.Background(), origin)
	if err != nil {
		t.Fatal(err)
	}
	gitIn(t, origin, "update-ref", "refs/pull/4/head", head)
	gitIn(t, origin, "switch", "-q", "-")
	gitIn(t, origin, "branch", "-D", "feature")
	clone = filepath.Join(t.TempDir(), "clone")
	gitIn(t, origin, "clone", "-q", origin, clone)
	return clone, origin, head
}

func TestFetchPull(t *testing.T) {
	ctx := context.Background()
	clone, _, head := pullRepo(t)
	if err := FetchPull(ctx, clone, "origin", 4, head); err != nil {
		t.Fatal(err)
	}
	if _, err := run(ctx, clone, "cat-file", "-e", head+"^{commit}"); err != nil {
		t.Errorf("head not fetched: %v", err)
	}
	// A commit the pull request does not have means it moved on.
	if err := FetchPull(ctx, clone, "origin", 4, strings.Repeat("a", 40)); err == nil || !strings.Contains(err.Error(), "Try again") {
		t.Errorf("moved pull request: err = %v", err)
	}
	for _, tc := range []struct {
		n      int
		commit string
	}{{0, head}, {4, "HEAD"}, {4, "--all"}} {
		if err := FetchPull(ctx, clone, "origin", tc.n, tc.commit); err == nil {
			t.Errorf("FetchPull(%d, %q) took bad input", tc.n, tc.commit)
		}
	}
}

func TestPushToOtherBranch(t *testing.T) {
	ctx := context.Background()
	clone, origin, _ := pullRepo(t)
	gitIn(t, clone, "switch", "-q", "-c", "tess/fix")
	gitIn(t, clone, "commit", "-q", "--allow-empty", "-m", "fix")
	if err := PushTo(ctx, clone, "origin", "tess/fix", "their-branch"); err != nil {
		t.Fatal(err)
	}
	want, _ := Head(ctx, clone)
	got, err := run(ctx, origin, "rev-parse", "refs/heads/their-branch")
	if err != nil || got != want {
		t.Errorf("origin their-branch = %q, %v; want %q", got, err, want)
	}
	if err := PushTo(ctx, clone, "origin", "tess/fix", "--force"); !errors.Is(err, ErrBadBranchName) {
		t.Errorf("PushTo(--force) err = %v", err)
	}
}
