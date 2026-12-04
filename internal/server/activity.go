// SPDX-License-Identifier: Apache-2.0

package server

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/tessaly-dev/tessaly/internal/checkpoint"
	"github.com/tessaly-dev/tessaly/internal/store"
	"github.com/tessaly-dev/tessaly/internal/workspace"
)

// activityPage is how many activity entries one request returns.
const activityPage = 100

type activityHandlers struct {
	ws          workspaceHandlers
	checkpoints *checkpoint.Taker
}

// activity returns a workspace's activity log, newest first. ?before=<id>
// pages back.
func (h activityHandlers) activity(w http.ResponseWriter, r *http.Request) {
	ws, ok := h.ws.find(w, r)
	if !ok {
		return
	}
	var before int64
	if v := r.URL.Query().Get("before"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 1 {
			writeError(w, http.StatusBadRequest, "before must be an entry ID")
			return
		}
		before = n
	}
	list, err := h.ws.store.ActivityLog(r.Context(), ws.ID, before, activityPage)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// checkpointView is a checkpoint with its changes in words.
type checkpointView struct {
	store.Checkpoint
	Changes string `json:"changes"`
}

func (h activityHandlers) list(w http.ResponseWriter, r *http.Request) {
	ws, ok := h.ws.find(w, r)
	if !ok {
		return
	}
	list, err := h.ws.store.Checkpoints(r.Context(), ws.ID)
	if err != nil {
		serverError(w, err)
		return
	}
	views := make([]checkpointView, len(list))
	for i, c := range list {
		views[i] = checkpointView{c, checkpoint.Describe(c)}
	}
	writeJSON(w, http.StatusOK, views)
}

// restore rolls the workspace's files back to a checkpoint and returns the
// checkpoint that holds the files from before, to undo it.
func (h activityHandlers) restore(w http.ResponseWriter, r *http.Request) {
	ws, ok := h.ws.find(w, r)
	if !ok {
		return
	}
	cp, err := strconv.ParseInt(r.PathValue("cp"), 10, 64)
	if err != nil || cp < 1 {
		writeError(w, http.StatusNotFound, "no such checkpoint")
		return
	}
	undo, err := h.checkpoints.Restore(r.Context(), ws.ID, cp)
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "no such checkpoint")
	case errors.Is(err, workspace.ErrConflict):
		writeError(w, http.StatusConflict, "stop the agent before you restore a checkpoint")
	case err != nil:
		serverError(w, err)
	default:
		writeJSON(w, http.StatusOK, checkpointView{undo, checkpoint.Describe(undo)})
	}
}
