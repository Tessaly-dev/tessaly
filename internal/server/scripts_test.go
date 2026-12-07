// SPDX-License-Identifier: Apache-2.0

package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/tessaly-dev/tessaly/internal/store"
)

func scriptsOf(t *testing.T, h http.Handler, c *creds, method, target, body string, want int) scriptsView {
	t.Helper()
	rec := send(t, h, method, target, body, c, nil)
	if rec.Code != want {
		t.Fatalf("%s %s = %d: %s", method, target, rec.Code, rec.Body)
	}
	var v scriptsView
	if want == http.StatusOK {
		if err := json.NewDecoder(rec.Body).Decode(&v); err != nil {
			t.Fatal(err)
		}
	}
	return v
}

func TestScriptsAPI(t *testing.T) {
	h := testHandler(t, testUI)
	c := signIn(t, h)
	repo := addRepoWithCommit(t, h, c)
	base := "/api/v1/repos/" + strconv.FormatInt(repo.ID, 10) + "/scripts"

	if v := scriptsOf(t, h, c, http.MethodGet, base, "", http.StatusOK); v.Exists {
		t.Fatalf("new repo has scripts: %+v", v)
	}

	// Saving from the UI writes the file and trusts it.
	v := scriptsOf(t, h, c, http.MethodPut, base, `{"test":"echo ok","dev":"sleep 60"}`, http.StatusOK)
	if !v.Exists || !v.Trusted || v.Scripts.Test != "echo ok" {
		t.Fatalf("after save: %+v", v)
	}
	scriptsOf(t, h, c, http.MethodPut, base, `{"test":"a\u0000b"}`, http.StatusBadRequest)

	// A change on disk, such as a pull, needs trust again.
	file := filepath.Join(repo.Path, ".tessaly", "scripts.toml")
	if err := os.WriteFile(file, []byte("test = \"echo changed\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	v = scriptsOf(t, h, c, http.MethodGet, base, "", http.StatusOK)
	if v.Trusted || v.Content != "test = \"echo changed\"\n" {
		t.Fatalf("after change: %+v", v)
	}

	rec := send(t, h, http.MethodPost, "/api/v1/workspaces", wsBody(repo.ID, "a"), c, nil)
	var ws store.Workspace
	if err := json.NewDecoder(rec.Body).Decode(&ws); err != nil {
		t.Fatal(err)
	}
	wsPath := "/api/v1/workspaces/" + strconv.FormatInt(ws.ID, 10) + "/scripts/"
	if rec := send(t, h, http.MethodPost, wsPath+"test/run", "", c, nil); rec.Code != http.StatusConflict {
		t.Fatalf("untrusted run = %d, want 409", rec.Code)
	}

	scriptsOf(t, h, c, http.MethodPost, base+"/trust", `{"hash":"0000"}`, http.StatusConflict)
	if v = scriptsOf(t, h, c, http.MethodPost, base+"/trust", `{"hash":"`+v.Hash+`"}`, http.StatusOK); !v.Trusted {
		t.Fatalf("after trust: %+v", v)
	}

	if rec := send(t, h, http.MethodPost, wsPath+"dev/run", "", c, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("missing script = %d, want 404", rec.Code)
	}
	if rec := send(t, h, http.MethodPost, wsPath+"build/run", "", c, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown name = %d, want 404", rec.Code)
	}
	if rec := send(t, h, http.MethodPost, wsPath+"test/run", "", c, nil); rec.Code != http.StatusOK {
		t.Fatalf("run = %d: %s", rec.Code, rec.Body)
	}

	// The workspace list shows the run, and it ends on its own.
	deadline := time.Now().Add(10 * time.Second)
	for {
		rec := send(t, h, http.MethodGet, "/api/v1/workspaces", "", c, nil)
		var list []workspaceView
		if err := json.NewDecoder(rec.Body).Decode(&list); err != nil {
			t.Fatal(err)
		}
		if s := list[0].Script; s != nil && s.Name == "test" && !s.Running && s.ExitCode != nil && *s.ExitCode == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("script did not end: %+v", list[0].Script)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if rec := send(t, h, http.MethodPost, wsPath+"stop", "", c, nil); rec.Code != http.StatusConflict {
		t.Fatalf("stop with none running = %d, want 409", rec.Code)
	}
}
