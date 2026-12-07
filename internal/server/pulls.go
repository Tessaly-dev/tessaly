// SPDX-License-Identifier: Apache-2.0

package server

import (
	"net/http"

	"github.com/tessaly-dev/tessaly/internal/forge"
	"github.com/tessaly-dev/tessaly/internal/store"
)

type pullHandlers struct {
	store   *store.Store
	changes forge.Changes
}

// list returns the repo's open pull requests, narrowed by the q search,
// for starting a workspace from one.
func (h pullHandlers) list(w http.ResponseWriter, r *http.Request) {
	repo, ok := issueHandlers{store: h.store}.repo(w, r)
	if !ok {
		return
	}
	if h.changes == nil {
		writeError(w, http.StatusConflict, forge.ErrUnsupported.Error())
		return
	}
	list, err := h.changes.OpenChanges(r.Context(), repo.Path, r.URL.Query().Get("q"))
	if err != nil {
		issueHandlers{}.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}
