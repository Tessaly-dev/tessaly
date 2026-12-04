// SPDX-License-Identifier: Apache-2.0

package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/tessaly-dev/tessaly/internal/store"
)

func activityKinds(t *testing.T, h http.Handler, c *creds, ws store.Workspace) []string {
	t.Helper()
	rec := send(t, h, http.MethodGet, wsPath(ws, "activity"), "", c, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("activity = %d: %s", rec.Code, rec.Body)
	}
	var list []store.Activity
	if err := json.NewDecoder(rec.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	kinds := make([]string, len(list))
	for i, a := range list {
		kinds[i] = a.Kind
	}
	return kinds
}

func checkpointsOf(t *testing.T, h http.Handler, c *creds, ws store.Workspace) []checkpointView {
	t.Helper()
	var list []checkpointView
	_ = json.NewDecoder(send(t, h, http.MethodGet, wsPath(ws, "checkpoints"), "", c, nil).Body).Decode(&list)
	return list
}

// waitCheckpoints waits until ws has n checkpoints. The taker works in the
// background, after the event that asks for one.
func waitCheckpoints(t *testing.T, h http.Handler, c *creds, ws store.Workspace, n int) []checkpointView {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if list := checkpointsOf(t, h, c, ws); len(list) >= n {
			return list
		}
		time.Sleep(20 * time.Millisecond) // The taker runs in its own goroutine.
	}
	t.Fatalf("workspace %d never got %d checkpoints", ws.ID, n)
	return nil
}

func TestActivityAndCheckpointsAPI(t *testing.T) {
	h := testHandler(t, testUI)
	c := signIn(t, h)
	ws := newWorkspace(t, h, c, "writer")

	if rec := send(t, h, http.MethodPost, wsPath(ws, "start"), startBody("write", "first"), c, nil); rec.Code != http.StatusOK {
		t.Fatalf("start = %d: %s", rec.Code, rec.Body)
	}
	waitState(t, h, c, ws.ID, "exited")
	first := waitCheckpoints(t, h, c, ws, 1)[0]
	if first.Files != 1 || first.Changes != "1 file changed (+1 −0)" {
		t.Errorf("checkpoint = %+v", first)
	}

	if rec := send(t, h, http.MethodPost, wsPath(ws, "start"), startBody("write", "second"), c, nil); rec.Code != http.StatusOK {
		t.Fatalf("start = %d: %s", rec.Code, rec.Body)
	}
	waitState(t, h, c, ws.ID, "exited")
	waitCheckpoints(t, h, c, ws, 2)

	kinds := activityKinds(t, h, c, ws)
	for _, want := range []string{"workspace.created", "agent.started", "agent.exited", "checkpoint.taken"} {
		if !slices.Contains(kinds, want) {
			t.Errorf("activity %v has no %s", kinds, want)
		}
	}
	if kinds[len(kinds)-1] != "workspace.created" {
		t.Errorf("oldest entry = %s, want workspace.created last", kinds[len(kinds)-1])
	}

	// Roll back to the first checkpoint, then undo it.
	rec := send(t, h, http.MethodPost, wsPath(ws, fmt.Sprintf("checkpoints/%d/restore", first.ID)), "", c, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("restore = %d: %s", rec.Code, rec.Body)
	}
	var undo checkpointView
	_ = json.NewDecoder(rec.Body).Decode(&undo)
	if got, _ := os.ReadFile(filepath.Join(ws.Path, "made.txt")); string(got) != "first\n" {
		t.Errorf("made.txt = %q after restore, want first", got)
	}
	rec = send(t, h, http.MethodPost, wsPath(ws, fmt.Sprintf("checkpoints/%d/restore", undo.ID)), "", c, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("undo = %d: %s", rec.Code, rec.Body)
	}
	if got, _ := os.ReadFile(filepath.Join(ws.Path, "made.txt")); string(got) != "second\n" {
		t.Errorf("made.txt = %q after undo, want second", got)
	}
	if kinds := activityKinds(t, h, c, ws); kinds[0] != "checkpoint.restored" && kinds[1] != "checkpoint.restored" {
		t.Errorf("newest activity = %v, want a restore", kinds[:2])
	}
}

func TestRestoreRejects(t *testing.T) {
	h := testHandler(t, testUI)
	c := signIn(t, h)
	ws := newWorkspace(t, h, c, "busy")

	if rec := send(t, h, http.MethodPost, wsPath(ws, "checkpoints/99/restore"), "", c, nil); rec.Code != http.StatusNotFound {
		t.Errorf("unknown checkpoint = %d, want 404", rec.Code)
	}
	if rec := send(t, h, http.MethodPost, wsPath(ws, "checkpoints/x/restore"), "", c, nil); rec.Code != http.StatusNotFound {
		t.Errorf("bad checkpoint = %d, want 404", rec.Code)
	}
	if rec := send(t, h, http.MethodGet, wsPath(ws, "activity?before=-1"), "", c, nil); rec.Code != http.StatusBadRequest {
		t.Errorf("bad before = %d, want 400", rec.Code)
	}

	// Take one by hand-starting and stopping an agent, then restore while
	// another runs.
	if rec := send(t, h, http.MethodPost, wsPath(ws, "start"), startBody("sleep", ""), c, nil); rec.Code != http.StatusOK {
		t.Fatalf("start = %d: %s", rec.Code, rec.Body)
	}
	send(t, h, http.MethodPost, wsPath(ws, "stop"), "", c, nil)
	cp := waitCheckpoints(t, h, c, ws, 1)[0]
	if rec := send(t, h, http.MethodPost, wsPath(ws, "start"), startBody("sleep", ""), c, nil); rec.Code != http.StatusOK {
		t.Fatalf("start = %d: %s", rec.Code, rec.Body)
	}
	defer send(t, h, http.MethodPost, wsPath(ws, "stop"), "", c, nil)
	rec := send(t, h, http.MethodPost, wsPath(ws, fmt.Sprintf("checkpoints/%d/restore", cp.ID)), "", c, nil)
	if rec.Code != http.StatusConflict {
		t.Errorf("restore while running = %d, want 409", rec.Code)
	}

	// Another workspace's checkpoint is not found here.
	other := newWorkspace(t, h, c, "other")
	if rec := send(t, h, http.MethodPost, wsPath(other, fmt.Sprintf("checkpoints/%d/restore", cp.ID)), "", c, nil); rec.Code != http.StatusNotFound {
		t.Errorf("other workspace's checkpoint = %d, want 404", rec.Code)
	}
}
