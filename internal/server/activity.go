// SPDX-License-Identifier: Apache-2.0

package server

import (
	"net/http"
	"strconv"
)

// activityPage is how many activity entries one request returns.
const activityPage = 100

type activityHandlers struct {
	ws workspaceHandlers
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
