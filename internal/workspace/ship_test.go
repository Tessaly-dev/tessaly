// SPDX-License-Identifier: Apache-2.0

package workspace

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tessaly-dev/tessaly/internal/events"
	"github.com/tessaly-dev/tessaly/internal/forge"
	"github.com/tessaly-dev/tessaly/internal/gitx"
	"github.com/tessaly-dev/tessaly/internal/scripts"
	"github.com/tessaly-dev/tessaly/internal/store"
)

// fakeForge records the pull requests it opens.
type fakeForge struct {
	opened []string
	err    error
}

func (f *fakeForge) OpenChange(_ context.Context, _, branch, base, title, body string) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	f.opened = append(f.opened, branch+"|"+base+"|"+title+"|"+body)
	return "https://github.com/acme/app/pull/7", nil
}

func (f *fakeForge) ChangeStatus(context.Context, string, string) (forge.ChangeStatus, error) {
	return forge.ChangeStatus{}, nil
}

// shipSetup returns a manager and a workspace whose repo has a bare
// origin remote and a git identity.
func shipSetup(t *testing.T) (*Manager, store.Workspace, string) {
	t.Helper()
	m, repo := setup(t)
	remote := t.TempDir()
	git(t, remote, "init", "-q", "--bare")
	git(t, repo.Path, "remote", "add", "origin", remote)
	git(t, repo.Path, "config", "user.name", "Test")
	git(t, repo.Path, "config", "user.email", "test@example.com")
	ws, err := m.Create(context.Background(), repo, "fix")
	if err != nil {
		t.Fatal(err)
	}
	return m, ws, remote
}

func TestShipCommitsPushesAndOpensPR(t *testing.T) {
	ctx := context.Background()
	m, ws, remote := shipSetup(t)
	f := &fakeForge{}

	if _, err := m.Ship(ctx, ws.ID, "Fix login", "", f); !errors.Is(err, ErrNothingToShip) {
		t.Fatalf("Ship(no changes) = %v, want ErrNothingToShip", err)
	}

	if err := os.WriteFile(filepath.Join(ws.Path, "login.go"), []byte("package login\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := m.Ship(ctx, ws.ID, "  Fix login  ", "Closes #1", f)
	if err != nil {
		t.Fatal(err)
	}
	if got.PRURL != "https://github.com/acme/app/pull/7" {
		t.Errorf("PRURL = %q", got.PRURL)
	}
	if len(f.opened) != 1 || f.opened[0] != "tess/fix||Fix login|Closes #1" {
		t.Errorf("opened = %q", f.opened)
	}
	if msg := git(t, ws.Path, "log", "-1", "--format=%s"); strings.TrimSpace(msg) != "Fix login" {
		t.Errorf("commit message = %q", msg)
	}
	if head, pushed := git(t, ws.Path, "rev-parse", "HEAD"), git(t, remote, "rev-parse", "tess/fix"); head != pushed {
		t.Errorf("remote has %s, want %s", pushed, head)
	}
	if stored, _ := m.store.Workspace(ctx, ws.ID); stored.PRURL != got.PRURL {
		t.Errorf("stored PRURL = %q", stored.PRURL)
	}

	// A second ship pushes new commits and does not open another pull request.
	if err := os.WriteFile(filepath.Join(ws.Path, "more.go"), []byte("package login\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Ship(ctx, ws.ID, "Add more", "", f); err != nil {
		t.Fatal(err)
	}
	if len(f.opened) != 1 {
		t.Errorf("opened %d pull requests, want 1", len(f.opened))
	}
	if head, pushed := git(t, ws.Path, "rev-parse", "HEAD"), git(t, remote, "rev-parse", "tess/fix"); head != pushed {
		t.Errorf("second push: remote has %s, want %s", pushed, head)
	}
}

func TestShipRefuses(t *testing.T) {
	ctx := context.Background()
	m, ws, _ := shipSetup(t)
	f := &fakeForge{}

	for _, title := range []string{"", "   ", "two\nlines", strings.Repeat("x", MaxTitle+1)} {
		if _, err := m.Ship(ctx, ws.ID, title, "", f); !errors.Is(err, ErrBadTitle) {
			t.Errorf("title %q: err = %v, want ErrBadTitle", title, err)
		}
	}
	if _, err := m.Ship(ctx, ws.ID, "t", strings.Repeat("x", MaxBody+1), f); !errors.Is(err, ErrBodyTooLong) {
		t.Errorf("long body: err = %v, want ErrBodyTooLong", err)
	}

	// A running agent, or another ship in progress, blocks shipping.
	if err := m.store.SetWorkspaceState(ctx, ws.ID, string(Running), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Ship(ctx, ws.ID, "t", "", f); !errors.Is(err, ErrConflict) {
		t.Errorf("running: err = %v, want ErrConflict", err)
	}
	if err := m.store.SetWorkspaceState(ctx, ws.ID, string(Exited), ""); err != nil {
		t.Fatal(err)
	}
	m.shipping[ws.ID] = true
	if _, err := m.Ship(ctx, ws.ID, "t", "", f); !errors.Is(err, ErrConflict) {
		t.Errorf("already shipping: err = %v, want ErrConflict", err)
	}
	repo, _ := m.store.Repo(ctx, ws.RepoID)
	if _, err := m.Archive(ctx, repo, ws); !errors.Is(err, ErrConflict) {
		t.Errorf("archive while shipping: err = %v, want ErrConflict", err)
	}
	delete(m.shipping, ws.ID)
}

func TestShipReportsFailedSteps(t *testing.T) {
	ctx := context.Background()
	m, ws, _ := shipSetup(t)
	if err := os.WriteFile(filepath.Join(ws.Path, "a.txt"), []byte("a\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	f := &fakeForge{err: errors.New("gh pr create: not signed in")}
	_, err := m.Ship(ctx, ws.ID, "t", "", f)
	var se *ShipError
	if !errors.As(err, &se) || se.Step != "open pull request" {
		t.Fatalf("err = %v, want a ShipError for the pull request step", err)
	}
	if m.shipping[ws.ID] {
		t.Error("workspace still marked as shipping after a failure")
	}

	git(t, ws.Path, "remote", "remove", "origin")
	if _, err := m.Ship(ctx, ws.ID, "t", "", &fakeForge{}); !errors.As(err, &se) || se.Step != "push" {
		t.Errorf("no remote: err = %v, want a ShipError for the push step", err)
	}
}

func TestShipOpensPRIntoBaseBranch(t *testing.T) {
	ctx := context.Background()
	m, ws, _ := shipSetup(t)
	repo, err := m.store.Repo(ctx, ws.RepoID)
	if err != nil {
		t.Fatal(err)
	}
	git(t, repo.Path, "branch", "release")
	ws, err = m.CreateFrom(ctx, repo, "hotfix", "release")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws.Path, "fix.go"), []byte("package fix\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := &fakeForge{}
	if _, err := m.Ship(ctx, ws.ID, "Hotfix", "", f); err != nil {
		t.Fatal(err)
	}
	if len(f.opened) != 1 || f.opened[0] != "tess/hotfix|release|Hotfix|" {
		t.Errorf("opened = %q, want a pull request into release", f.opened)
	}
}

// prSetup adds pull request #3 from branch "feature" to the bare origin of
// shipSetup, and returns the manager, the repo, origin and the change.
func prSetup(t *testing.T, fork bool) (*Manager, store.Repo, string, forge.Change) {
	t.Helper()
	ctx := context.Background()
	m, ws, remote := shipSetup(t)
	repo, err := m.store.Repo(ctx, ws.RepoID)
	if err != nil {
		t.Fatal(err)
	}
	git(t, repo.Path, "switch", "-q", "-c", "feature")
	git(t, repo.Path, "commit", "-q", "--allow-empty", "-m", "feature")
	head := strings.TrimSpace(git(t, repo.Path, "rev-parse", "HEAD"))
	git(t, repo.Path, "push", "-q", "origin", "feature")
	git(t, remote, "update-ref", "refs/pull/3/head", head)
	git(t, repo.Path, "switch", "-q", "-")
	git(t, repo.Path, "branch", "-D", "-q", "feature")
	ch := forge.Change{Number: 3, Title: "Feature", URL: "https://github.com/acme/app/pull/3", HeadBranch: "feature", HeadSHA: head, Fork: fork}
	return m, repo, remote, ch
}

func TestShipPushesToTheStartingPullRequest(t *testing.T) {
	ctx := context.Background()
	m, repo, remote, ch := prSetup(t, false)
	ws, err := m.CreateFromChange(ctx, repo, "pr-3", ch)
	if err != nil {
		t.Fatal(err)
	}
	if ws.Base != ch.HeadSHA || ws.PRURL != ch.URL || ws.PushBranch != "feature" {
		t.Errorf("ws = %+v, want it on the pull request's head", ws)
	}
	if err := os.WriteFile(filepath.Join(ws.Path, "review.go"), []byte("package review\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := &fakeForge{}
	if _, err := m.Ship(ctx, ws.ID, "Address review", "", f); err != nil {
		t.Fatal(err)
	}
	if len(f.opened) != 0 {
		t.Errorf("opened %q, want no new pull request", f.opened)
	}
	if head, pushed := git(t, ws.Path, "rev-parse", "HEAD"), git(t, remote, "rev-parse", "feature"); head != pushed {
		t.Errorf("origin feature = %s, want %s", pushed, head)
	}

	// Someone else pushed to the pull request. Shipping never forces.
	git(t, remote, "update-ref", "refs/heads/feature", ch.HeadSHA)
	if err := os.WriteFile(filepath.Join(ws.Path, "more.go"), []byte("package review\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	git(t, repo.Path, "commit", "-q", "--allow-empty", "-m", "unrelated")
	other := strings.TrimSpace(git(t, repo.Path, "rev-parse", "HEAD"))
	git(t, remote, "fetch", "-q", repo.Path, other)
	git(t, remote, "update-ref", "refs/heads/feature", other)
	var se *ShipError
	if _, err := m.Ship(ctx, ws.ID, "More", "", f); !errors.As(err, &se) || se.Step != "push" {
		t.Errorf("Ship over someone else's commits = %v, want a push error", err)
	}
}

func TestShipFromForkPullRequestOpensNewOne(t *testing.T) {
	ctx := context.Background()
	m, repo, _, ch := prSetup(t, true)
	ws, err := m.CreateFromChange(ctx, repo, "pr-3", ch)
	if err != nil {
		t.Fatal(err)
	}
	if ws.PRURL != "" || ws.PushBranch != "" {
		t.Errorf("ws = %+v, want no pull request or push branch for a fork", ws)
	}
	if err := os.WriteFile(filepath.Join(ws.Path, "fix.go"), []byte("package fix\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := &fakeForge{}
	if _, err := m.Ship(ctx, ws.ID, "Take over", "", f); err != nil {
		t.Fatal(err)
	}
	if len(f.opened) != 1 || f.opened[0] != "tess/pr-3||Take over|" {
		t.Errorf("opened = %q, want a new pull request into the default branch", f.opened)
	}
}

func TestCreateFromChangeRefuses(t *testing.T) {
	ctx := context.Background()
	m, repo, _, ch := prSetup(t, false)
	bad := ch
	bad.HeadBranch = "--force"
	if _, err := m.CreateFromChange(ctx, repo, "a", bad); !errors.Is(err, gitx.ErrBadBranchName) {
		t.Errorf("bad branch: err = %v", err)
	}
	moved := ch
	moved.HeadSHA = strings.Repeat("b", 40)
	if _, err := m.CreateFromChange(ctx, repo, "b", moved); !errors.Is(err, ErrFetch) {
		t.Errorf("moved head: err = %v", err)
	}
}

// A fork's code was written outside the repo, so trusted setup must not run
// on it by itself. A pull request from the repo's own branch runs setup.
func TestSetupSkipsForkPullRequests(t *testing.T) {
	for _, fork := range []bool{false, true} {
		ctx := context.Background()
		m, repo, _, ch := prSetup(t, fork)
		m.Events = events.New(m.store)
		writeScripts(t, m, repo, scripts.Scripts{Setup: "touch ran"}, true)
		ws, err := m.CreateFromChange(ctx, repo, "pr-3", ch)
		if err != nil {
			t.Fatal(err)
		}
		if !fork {
			if code := waitScript(t, m, ws.ID); code != 0 {
				t.Fatalf("setup exited with %d", code)
			}
			continue
		}
		if m.Script(ws.ID) != nil {
			t.Fatal("setup ran on a fork's code")
		}
		log, err := m.store.ActivityLog(ctx, ws.ID, 0, 10)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, a := range log {
			found = found || strings.Contains(a.Summary, ErrForkSetup.Error())
		}
		if !found {
			t.Errorf("activity = %+v, want a note that setup did not run", log)
		}
		// Running it by hand still works once you have looked.
		if err := m.RunScript(ctx, repo, ws, "setup"); err != nil {
			t.Fatal(err)
		}
		if code := waitScript(t, m, ws.ID); code != 0 {
			t.Fatalf("setup by hand exited with %d", code)
		}
	}
}
