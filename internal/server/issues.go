// SPDX-License-Identifier: Apache-2.0

package server

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/tessaly-dev/tessaly/internal/forge"
	"github.com/tessaly-dev/tessaly/internal/store"
)

// maxIssueError caps the gh message a failed issue call returns.
const maxIssueError = 500

type issueHandlers struct {
	store   *store.Store
	tracker forge.Tracker
}

// repo finds the repo in the path, or writes an error.
func (h issueHandlers) repo(w http.ResponseWriter, r *http.Request) (store.Repo, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err == nil {
		repo, err := h.store.Repo(r.Context(), id)
		if err == nil {
			return repo, true
		}
		if !errors.Is(err, store.ErrNotFound) {
			serverError(w, err)
			return store.Repo{}, false
		}
	}
	writeError(w, http.StatusNotFound, "no such repository")
	return store.Repo{}, false
}

// list returns the repo's open issues, narrowed by the q search.
func (h issueHandlers) list(w http.ResponseWriter, r *http.Request) {
	repo, ok := h.repo(w, r)
	if !ok {
		return
	}
	list, err := h.tracker.Issues(r.Context(), repo.Path, r.URL.Query().Get("q"))
	if err != nil {
		h.fail(w, err)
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
	repo, ok := h.repo(w, r)
	if !ok {
		return
	}
	is, err := h.tracker.Issue(r.Context(), repo.Path, r.PathValue("ref"))
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, issueView{Issue: is, Prompt: forge.IssuePrompt("GitHub", is)})
}

func (h issueHandlers) fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, forge.ErrBadRef), errors.Is(err, forge.ErrBadChange):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, forge.ErrUnsupported), errors.Is(err, forge.ErrNoCLI):
		writeError(w, http.StatusConflict, err.Error())
	default:
		msg := err.Error()
		if len(msg) > maxIssueError {
			msg = msg[:maxIssueError]
		}
		writeError(w, http.StatusBadGateway, msg)
	}
}
