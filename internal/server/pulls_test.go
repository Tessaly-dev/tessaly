// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os/exec"
	"strings"
	"testing"

	"github.com/tessaly-dev/tessaly/internal/forge"
	"github.com/tessaly-dev/tessaly/internal/store"
)

// fakeChanges serves pull request #3 at head, or err.
type fakeChanges struct {
	head string
	err  error
}

func (f fakeChanges) OpenChanges(context.Context, string, string) ([]forge.Change, error) {
	return []forge.Change{f.change()}, f.err
}

func (f fakeChanges) Change(_ context.Context, _ string, n int) (forge.Change, error) {
	if f.err != nil {
		return forge.Change{}, f.err
	}
	c := f.change()
	c.Number = n
	return c, nil
}

func (f fakeChanges) change() forge.Change {
	return forge.Change{Number: 3, Title: "Feature", URL: "https://github.com/acme/app/pull/3", HeadBranch: "feature", HeadSHA: f.head}
}

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// pullServer returns a signed-in handler and a repo whose bare origin has
// pull request ref 3 at the repo's HEAD.
func pullServer(t *testing.T, f *fakeChanges) (http.Handler, *creds, store.Repo) {
	t.Helper()
	cfg := testConfig(t, testPort, testUI)
	cfg.Changes = f
	h := Handler(cfg)
	c := signIn(t, h)
	repo := addRepoWithCommit(t, h, c)
	origin := t.TempDir()
	runGit(t, origin, "init", "-q", "--bare")
	runGit(t, repo.Path, "remote", "add", "origin", origin)
	f.head = runGit(t, repo.Path, "rev-parse", "HEAD")
	runGit(t, repo.Path, "push", "-q", "origin", "HEAD:refs/pull/3/head")
	return h, c, repo
}

func TestPullsAPI(t *testing.T) {
	f := &fakeChanges{}
	h, c, repo := pullServer(t, f)

	rec := send(t, h, http.MethodGet, fmt.Sprintf("/api/v1/repos/%d/pulls", repo.ID), "", c, nil)
	var list []forge.Change
	if rec.Code != http.StatusOK || json.NewDecoder(rec.Body).Decode(&list) != nil || len(list) != 1 || list[0].Number != 3 {
		t.Fatalf("list = %d %+v", rec.Code, list)
	}

	body := fmt.Sprintf(`{"repoId":%d,"name":"pr-3","pr":3}`, repo.ID)
	rec = send(t, h, http.MethodPost, "/api/v1/workspaces", body, c, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d: %s", rec.Code, rec.Body)
	}
	var ws store.Workspace
	if err := json.NewDecoder(rec.Body).Decode(&ws); err != nil || ws.PRURL != "https://github.com/acme/app/pull/3" || ws.PushBranch != "feature" || ws.Base != f.head {
		t.Errorf("ws = %+v, %v", ws, err)
	}

	both := fmt.Sprintf(`{"repoId":%d,"name":"x","pr":3,"base":"main"}`, repo.ID)
	if rec := send(t, h, http.MethodPost, "/api/v1/workspaces", both, c, nil); rec.Code != http.StatusBadRequest {
		t.Errorf("pr and base = %d, want 400", rec.Code)
	}
}

func TestPullsAPIErrors(t *testing.T) {
	f := &fakeChanges{err: forge.ErrBadChange}
	h, c, repo := pullServer(t, f)
	body := fmt.Sprintf(`{"repoId":%d,"name":"x","pr":3}`, repo.ID)
	if rec := send(t, h, http.MethodPost, "/api/v1/workspaces", body, c, nil); rec.Code != http.StatusBadRequest {
		t.Errorf("closed pull request = %d, want 400", rec.Code)
	}
	f.err = nil
	moved := fmt.Sprintf(`{"repoId":%d,"name":"y","pr":4}`, repo.ID)
	if rec := send(t, h, http.MethodPost, "/api/v1/workspaces", moved, c, nil); rec.Code != http.StatusBadGateway {
		t.Errorf("missing pull ref = %d, want 502: %s", rec.Code, rec.Body)
	}
	if rec := send(t, h, http.MethodGet, "/api/v1/repos/999/pulls", "", c, nil); rec.Code != http.StatusNotFound {
		t.Errorf("unknown repo = %d, want 404", rec.Code)
	}

	// Without a code host that lists pull requests, the routes say so.
	h2 := testHandler(t, testUI)
	c2 := signIn(t, h2)
	repo2 := addRepoWithCommit(t, h2, c2)
	if rec := send(t, h2, http.MethodGet, fmt.Sprintf("/api/v1/repos/%d/pulls", repo2.ID), "", c2, nil); rec.Code != http.StatusConflict {
		t.Errorf("no code host = %d, want 409", rec.Code)
	}
}
