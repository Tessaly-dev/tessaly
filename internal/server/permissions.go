// SPDX-License-Identifier: Apache-2.0

package server

import (
	"errors"
	"net/http"

	"github.com/tessaly-dev/tessaly/internal/agent"
	"github.com/tessaly-dev/tessaly/internal/store"
	"github.com/tessaly-dev/tessaly/internal/workspace"
)

// permissionHandlers read and set permission modes: the default for new
// workspaces, and each workspace's own. Turning on full access needs a
// fresh passkey check once a passkey exists.
type permissionHandlers struct {
	store *store.Store
	ws    workspaceHandlers
	// fresh reports whether r may go ahead with a change that needs a
	// fresh passkey check, and replies with the error when it may not.
	fresh func(w http.ResponseWriter, r *http.Request) bool
}

type modeBody struct {
	Mode string `json:"mode"`
}

// readMode reads a valid mode from r, and checks a fresh passkey for full
// access. It replies with the error when it returns false.
func (h permissionHandlers) readMode(w http.ResponseWriter, r *http.Request) (string, bool) {
	var body modeBody
	if !readJSON(w, r, &body) {
		return "", false
	}
	if !agent.ValidMode(body.Mode) {
		writeError(w, http.StatusBadRequest, workspace.ErrBadMode.Error())
		return "", false
	}
	if body.Mode == agent.FullAccess && !h.fresh(w, r) {
		return "", false
	}
	return body.Mode, true
}

// getDefault replies with the mode new workspaces start in.
func (h permissionHandlers) getDefault(w http.ResponseWriter, r *http.Request) {
	mode, err := h.store.PermissionMode(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, modeBody{Mode: mode})
}

// setDefault sets the mode new workspaces start in. Workspaces that exist
// keep theirs.
func (h permissionHandlers) setDefault(w http.ResponseWriter, r *http.Request) {
	mode, ok := h.readMode(w, r)
	if !ok {
		return
	}
	if err := h.store.SetPermissionMode(r.Context(), mode); err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, modeBody{Mode: mode})
}

// setWorkspace sets one workspace's mode.
func (h permissionHandlers) setWorkspace(w http.ResponseWriter, r *http.Request) {
	ws, ok := h.ws.find(w, r)
	if !ok {
		return
	}
	mode, ok := h.readMode(w, r)
	if !ok {
		return
	}
	ws, err := h.ws.manager.SetPermissionMode(r.Context(), ws.ID, mode)
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "no such workspace")
	case err != nil:
		serverError(w, err)
	default:
		writeJSON(w, http.StatusOK, ws)
	}
}

// createMode returns the mode a new workspace starts in: the one asked
// for, or the default when none is. Picking full access when it is not the
// default needs a fresh passkey check. It replies with the error when it
// returns false.
func (h permissionHandlers) createMode(w http.ResponseWriter, r *http.Request, asked string) (string, bool) {
	def, err := h.store.PermissionMode(r.Context())
	if err != nil {
		serverError(w, err)
		return "", false
	}
	switch {
	case asked == "":
		return def, true
	case !agent.ValidMode(asked):
		writeError(w, http.StatusBadRequest, workspace.ErrBadMode.Error())
		return "", false
	case asked == agent.FullAccess && def != agent.FullAccess && !h.fresh(w, r):
		return "", false
	}
	return asked, true
}
