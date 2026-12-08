// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/tessaly-dev/tessaly/internal/store"
)

func decodeWS(t *testing.T, body []byte) store.Workspace {
	t.Helper()
	var ws store.Workspace
	if err := json.Unmarshal(body, &ws); err != nil {
		t.Fatal(err)
	}
	return ws
}

func TestPermissionModes(t *testing.T) {
	h := testHandler(t, testUI)
	c := signIn(t, h)
	repo := addRepoWithCommit(t, h, c)

	rec := send(t, h, http.MethodGet, "/api/v1/permissions", "", c, nil)
	if rec.Code != http.StatusOK || rec.Body.String() != "{\"mode\":\"supervised\"}\n" {
		t.Fatalf("default = %d %s, want supervised", rec.Code, rec.Body)
	}
	if rec := send(t, h, http.MethodPut, "/api/v1/permissions", `{"mode":"yolo"}`, c, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad mode = %d, want 400", rec.Code)
	}
	if rec := send(t, h, http.MethodPut, "/api/v1/permissions", `{"mode":"auto-edit"}`, c, nil); rec.Code != http.StatusOK {
		t.Fatalf("set default = %d %s", rec.Code, rec.Body)
	}

	// A new workspace starts in the default, or in the mode asked for.
	rec = send(t, h, http.MethodPost, "/api/v1/workspaces", wsBody(repo.ID, "one"), c, nil)
	if ws := decodeWS(t, rec.Body.Bytes()); rec.Code != http.StatusCreated || ws.PermissionMode != "auto-edit" {
		t.Fatalf("create = %d %+v, want auto-edit", rec.Code, ws)
	}
	body := fmt.Sprintf(`{"repoId":%d,"name":"two","permissionMode":"supervised"}`, repo.ID)
	rec = send(t, h, http.MethodPost, "/api/v1/workspaces", body, c, nil)
	ws := decodeWS(t, rec.Body.Bytes())
	if rec.Code != http.StatusCreated || ws.PermissionMode != "supervised" {
		t.Fatalf("create = %d %+v, want supervised", rec.Code, ws)
	}
	body = fmt.Sprintf(`{"repoId":%d,"name":"three","permissionMode":"nope"}`, repo.ID)
	if rec := send(t, h, http.MethodPost, "/api/v1/workspaces", body, c, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad mode on create = %d, want 400", rec.Code)
	}

	path := fmt.Sprintf("/api/v1/workspaces/%d/permissions", ws.ID)
	rec = send(t, h, http.MethodPut, path, `{"mode":"full"}`, c, nil)
	if ws := decodeWS(t, rec.Body.Bytes()); rec.Code != http.StatusOK || ws.PermissionMode != "full" {
		t.Fatalf("set workspace = %d %+v, want full", rec.Code, ws)
	}
	if rec := send(t, h, http.MethodPut, "/api/v1/workspaces/999/permissions", `{"mode":"full"}`, c, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("missing workspace = %d, want 404", rec.Code)
	}
}

// Once a passkey exists, turning on full access needs a fresh check.
// Careful modes never do.
func TestFullAccessNeedsFreshPasskey(t *testing.T) {
	cfg := testConfig(t, testPort, testUI)
	if err := cfg.Auth.EnablePasskeys(cfg.Store, testPort, nil, true); err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.Store.AddPasskey(context.Background(), []byte("cred"), "Laptop", []byte("{}")); err != nil {
		t.Fatal(err)
	}
	h := Handler(cfg)
	c := signIn(t, h)
	repo := addRepoWithCommit(t, h, c)

	rec := send(t, h, http.MethodPost, "/api/v1/workspaces", wsBody(repo.ID, "one"), c, nil)
	ws := decodeWS(t, rec.Body.Bytes())
	path := fmt.Sprintf("/api/v1/workspaces/%d/permissions", ws.ID)
	full := fmt.Sprintf(`{"repoId":%d,"name":"two","permissionMode":"full"}`, repo.ID)
	for _, req := range []struct{ method, path, body string }{
		{"PUT", "/api/v1/permissions", `{"mode":"full"}`},
		{"PUT", path, `{"mode":"full"}`},
		{"POST", "/api/v1/workspaces", full},
	} {
		if rec := send(t, h, req.method, req.path, req.body, c, nil); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s = %d, want 403", req.method, req.path, rec.Code)
		}
	}
	if rec := send(t, h, http.MethodPut, path, `{"mode":"auto-edit"}`, c, nil); rec.Code != http.StatusOK {
		t.Errorf("auto-edit = %d, want 200", rec.Code)
	}
	if rec := send(t, h, http.MethodPut, "/api/v1/permissions", `{"mode":"auto-edit"}`, c, nil); rec.Code != http.StatusOK {
		t.Errorf("default auto-edit = %d, want 200", rec.Code)
	}

	// With full access as the default, which took a fresh check to set,
	// new workspaces start in it without another one.
	if err := cfg.Store.SetPermissionMode(context.Background(), "full"); err != nil {
		t.Fatal(err)
	}
	rec = send(t, h, http.MethodPost, "/api/v1/workspaces", wsBody(repo.ID, "three"), c, nil)
	if ws := decodeWS(t, rec.Body.Bytes()); rec.Code != http.StatusCreated || ws.PermissionMode != "full" {
		t.Errorf("create = %d %+v, want full", rec.Code, ws)
	}
}
