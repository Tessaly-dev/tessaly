// SPDX-License-Identifier: Apache-2.0

package server

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"testing"

	"github.com/tessaly-dev/tessaly/internal/store"
)

func activityOf(t *testing.T, h http.Handler, c *creds, ws store.Workspace, query string) []store.Activity {
	t.Helper()
	rec := send(t, h, http.MethodGet, wsPath(ws, "activity"+query), "", c, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("activity = %d: %s", rec.Code, rec.Body)
	}
	var list []store.Activity
	if err := json.NewDecoder(rec.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	return list
}

func TestActivityAPI(t *testing.T) {
	h := testHandler(t, testUI)
	c := signIn(t, h)
	ws := newWorkspace(t, h, c, "writer")

	if rec := send(t, h, http.MethodPost, wsPath(ws, "start"), startBody("write", "first"), c, nil); rec.Code != http.StatusOK {
		t.Fatalf("start = %d: %s", rec.Code, rec.Body)
	}
	waitState(t, h, c, ws.ID, "exited")

	list := activityOf(t, h, c, ws, "")
	kinds := make([]string, len(list))
	for i, a := range list {
		kinds[i] = a.Kind
	}
	for _, want := range []string{"workspace.created", "agent.started", "agent.exited"} {
		if !slices.Contains(kinds, want) {
			t.Errorf("activity %v has no %s", kinds, want)
		}
	}
	if kinds[len(kinds)-1] != "workspace.created" {
		t.Errorf("oldest entry = %s, want workspace.created last", kinds[len(kinds)-1])
	}
	for _, a := range list {
		if a.Kind == "agent.started" && a.Data["prompt"] != "first" {
			t.Errorf("started entry = %+v, want the prompt", a)
		}
	}

	// Paging back from the newest entry skips it.
	older := activityOf(t, h, c, ws, "?before="+strconv.FormatInt(list[0].ID, 10))
	if len(older) != len(list)-1 {
		t.Errorf("before page has %d entries, want %d", len(older), len(list)-1)
	}
}

func TestActivityAPIRejects(t *testing.T) {
	h := testHandler(t, testUI)
	c := signIn(t, h)
	ws := newWorkspace(t, h, c, "busy")
	for _, q := range []string{"?before=-1", "?before=x"} {
		if rec := send(t, h, http.MethodGet, wsPath(ws, "activity"+q), "", c, nil); rec.Code != http.StatusBadRequest {
			t.Errorf("activity%s = %d, want 400", q, rec.Code)
		}
	}
	if rec := send(t, h, http.MethodGet, "/api/v1/workspaces/999/activity", "", c, nil); rec.Code != http.StatusNotFound {
		t.Errorf("unknown workspace = %d, want 404", rec.Code)
	}
}
