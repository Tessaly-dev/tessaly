// SPDX-License-Identifier: Apache-2.0

package server

import (
	"net/http"

	"github.com/tessaly-dev/tessaly/internal/forge"
	"github.com/tessaly-dev/tessaly/internal/store"
)

type issueHandlers struct {
	store   *store.Store
	tracker forge.Tracker
}

// list returns the repo's open issues, narrowed by the q search.
func (h issueHandlers) list(w http.ResponseWriter, r *http.Request) {
	repo, ok := findRepo(w, r, h.store)
	if !ok {
		return
	}
	list, err := h.tracker.Issues(r.Context(), repo.Path, r.URL.Query().Get("q"))
	if err != nil {
		forgeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// issueView is one issue with the prompt the agent starts from.
type issueView struct {
	forge.Issue
	Prompt string `json:"prompt"`
}

// get returns one issue and its agent prompt, which marks the issue's text
// as untrusted.
func (h issueHandlers) get(w http.ResponseWriter, r *http.Request) {
	repo, ok := findRepo(w, r, h.store)
	if !ok {
		return
	}
	is, err := h.tracker.Issue(r.Context(), repo.Path, r.PathValue("ref"))
	if err != nil {
		forgeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, issueView{Issue: is, Prompt: forge.IssuePrompt("GitHub", is)})
}
