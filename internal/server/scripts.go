// SPDX-License-Identifier: Apache-2.0

package server

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/tessaly-dev/tessaly/internal/scripts"
	"github.com/tessaly-dev/tessaly/internal/store"
	"github.com/tessaly-dev/tessaly/internal/workspace"
)

// scriptHandlers serve a repo's scripts file and run its scripts in
// workspaces. The file comes from the repo, so it runs only once you trust
// its exact content. Trusting and saving need a fresh passkey check when
// you have a passkey, like adding an agent.
type scriptHandlers struct {
	store *store.Store
	ws    workspaceHandlers
}

// scriptsView is the scripts file as the UI shows it.
type scriptsView struct {
	// Exists is false when the repo has no scripts file.
	Exists  bool            `json:"exists"`
	Scripts scripts.Scripts `json:"scripts"`
	// Content is the file as it is, for you to review before you trust it.
	Content string `json:"content"`
	Hash    string `json:"hash"`
	Trusted bool   `json:"trusted"`
	// Error says why the file could not be read, such as a typo.
	Error string `json:"error,omitempty"`
}

func (h scriptHandlers) repo(w http.ResponseWriter, r *http.Request) (store.Repo, bool) {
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

func (h scriptHandlers) view(w http.ResponseWriter, r *http.Request, repo store.Repo) {
	f, trusted, err := h.ws.manager.LoadScripts(r.Context(), repo)
	switch {
	case errors.Is(err, scripts.ErrNone):
		writeJSON(w, http.StatusOK, scriptsView{})
	case err != nil:
		// The error names the file in the repo and what is wrong in it.
		writeJSON(w, http.StatusOK, scriptsView{Exists: true, Error: err.Error()})
	default:
		writeJSON(w, http.StatusOK, scriptsView{Exists: true, Scripts: f.Scripts, Content: f.Content, Hash: f.Hash, Trusted: trusted})
	}
}

func (h scriptHandlers) get(w http.ResponseWriter, r *http.Request) {
	if repo, ok := h.repo(w, r); ok {
		h.view(w, r, repo)
	}
}

// save writes the scripts file from the UI and trusts it, since you wrote it.
func (h scriptHandlers) save(w http.ResponseWriter, r *http.Request) {
	repo, ok := h.repo(w, r)
	var body scripts.Scripts
	if !ok || !readJSON(w, r, &body) {
		return
	}
	f, err := scripts.Write(repo.Path, body)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := h.store.TrustScripts(r.Context(), repo.ID, f.Hash); err != nil {
		serverError(w, err)
		return
	}
	h.view(w, r, repo)
}

// trust trusts the scripts file, but only the content you reviewed: hash
// must match the file as it is now.
func (h scriptHandlers) trust(w http.ResponseWriter, r *http.Request) {
	repo, ok := h.repo(w, r)
	var body struct {
		Hash string `json:"hash"`
	}
	if !ok || !readJSON(w, r, &body) {
		return
	}
	f, err := scripts.Read(repo.Path)
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if f.Hash != body.Hash {
		writeError(w, http.StatusConflict, "the scripts file changed. Review it again")
		return
	}
	if err := h.store.TrustScripts(r.Context(), repo.ID, f.Hash); err != nil {
		serverError(w, err)
		return
	}
	h.view(w, r, repo)
}

func (h scriptHandlers) run(w http.ResponseWriter, r *http.Request) {
	ws, ok := h.ws.find(w, r)
	if !ok {
		return
	}
	repo, err := h.store.Repo(r.Context(), ws.RepoID)
	if err != nil {
		serverError(w, err)
		return
	}
	err = h.ws.manager.RunScript(r.Context(), repo, ws, r.PathValue("name"))
	switch {
	case errors.Is(err, workspace.ErrUnknownScript):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, workspace.ErrUntrusted), errors.Is(err, workspace.ErrScriptRunning):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, workspace.ErrConflict):
		writeError(w, http.StatusConflict, "this workspace has no folder to run scripts in")
	case errors.Is(err, workspace.ErrTooManyRunning):
		writeError(w, http.StatusTooManyRequests, "too many scripts are running. Stop one first")
	case errors.Is(err, scripts.ErrNone):
		writeError(w, http.StatusNotFound, err.Error())
	case err != nil:
		// A bad scripts file is the usual cause, and the message names it.
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeJSON(w, http.StatusOK, h.ws.manager.Script(ws.ID))
	}
}

func (h scriptHandlers) stop(w http.ResponseWriter, r *http.Request) {
	ws, ok := h.ws.find(w, r)
	if !ok {
		return
	}
	if err := h.ws.manager.StopScript(r.Context(), ws.ID); errors.Is(err, workspace.ErrNoScript) {
		writeError(w, http.StatusConflict, err.Error())
		return
	} else if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h.ws.manager.Script(ws.ID))
}

// terminal streams the workspace's script output, like the agent terminal.
func (h scriptHandlers) terminal(w http.ResponseWriter, r *http.Request) {
	ws, ok := h.ws.find(w, r)
	if !ok {
		return
	}
	streamTerminal(w, r, h.ws.manager.ScriptProcess(ws.ID), h.ws.manager.ScriptLogPath(ws.ID))
}
