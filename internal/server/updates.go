// SPDX-License-Identifier: Apache-2.0

package server

import (
	"errors"
	"net/http"

	"github.com/tessaly-dev/tessaly/internal/updates"
)

type updateHandlers struct {
	checker *updates.Checker
}

// status tells the UI whether a newer release exists, and whether checks run.
func (h updateHandlers) status(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.checker.Status(r.Context()))
}

// set turns update checks on or off from the UI.
func (h updateHandlers) set(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if body.Enabled == nil {
		writeError(w, http.StatusBadRequest, "send enabled: true or false")
		return
	}
	err := h.checker.SetEnabled(r.Context(), *body.Enabled)
	if errors.Is(err, updates.ErrLocked) {
		writeError(w, http.StatusConflict, "Update checks are turned off in config.toml. Remove check = false there first.")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h.checker.Status(r.Context()))
}
