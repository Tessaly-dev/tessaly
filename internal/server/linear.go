// SPDX-License-Identifier: Apache-2.0

package server

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/tessaly-dev/tessaly/internal/forge"
	"github.com/tessaly-dev/tessaly/internal/linear"
	"github.com/tessaly-dev/tessaly/internal/secret"
	"github.com/tessaly-dev/tessaly/internal/store"
)

// errLinearOff means the Linear extension is turned off.
var errLinearOff = errors.New("the Linear extension is turned off. Turn it on in Settings, Extensions")

type linearHandlers struct {
	store  *store.Store
	keys   secret.Store
	client linear.Client
}

// linearView is the Linear extension's settings as the UI sees them. The
// key itself never leaves the daemon.
type linearView struct {
	store.LinearSettings
	HasKey bool `json:"hasKey"`
}

func (h linearHandlers) get(w http.ResponseWriter, r *http.Request) {
	v, err := h.store.Linear(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	key, err := h.keys.Get(r.Context(), linear.KeyName)
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, linearView{LinearSettings: v, HasKey: key != ""})
}

// set turns the extension on or off and picks the team.
func (h linearHandlers) set(w http.ResponseWriter, r *http.Request) {
	var body store.LinearSettings
	if !readJSON(w, r, &body) {
		return
	}
	if !linear.ValidTeam(body.Team) {
		writeError(w, http.StatusBadRequest, "a team key is letters, digits and _, such as ENG")
		return
	}
	if err := h.store.SetLinear(r.Context(), body); err != nil {
		serverError(w, err)
		return
	}
	slog.Info("linear settings changed", "enabled", body.Enabled, "team", body.Team)
	h.get(w, r)
}

// setKey saves the API key. It is write-only: no route returns it.
func (h linearHandlers) setKey(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Key string `json:"key"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if !linear.ValidKey(body.Key) {
		writeError(w, http.StatusBadRequest, "that does not look like a Linear API key")
		return
	}
	if err := h.keys.Set(r.Context(), linear.KeyName, body.Key); err != nil {
		serverError(w, err)
		return
	}
	slog.Info("linear api key saved")
	h.get(w, r)
}

func (h linearHandlers) removeKey(w http.ResponseWriter, r *http.Request) {
	if err := h.keys.Delete(r.Context(), linear.KeyName); err != nil {
		serverError(w, err)
		return
	}
	slog.Info("linear api key removed")
	h.get(w, r)
}

// ready returns the key and team when the extension is on, or writes an
// error.
func (h linearHandlers) ready(w http.ResponseWriter, r *http.Request) (string, string, bool) {
	v, err := h.store.Linear(r.Context())
	if err != nil {
		serverError(w, err)
		return "", "", false
	}
	if !v.Enabled {
		writeError(w, http.StatusConflict, errLinearOff.Error())
		return "", "", false
	}
	key, err := h.keys.Get(r.Context(), linear.KeyName)
	if err != nil {
		serverError(w, err)
		return "", "", false
	}
	if key == "" {
		writeError(w, http.StatusConflict, linear.ErrNoKey.Error())
		return "", "", false
	}
	return key, v.Team, true
}

func (h linearHandlers) issues(w http.ResponseWriter, r *http.Request) {
	key, team, ok := h.ready(w, r)
	if !ok {
		return
	}
	list, err := h.client.Issues(r.Context(), key, team, r.URL.Query().Get("q"))
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (h linearHandlers) issue(w http.ResponseWriter, r *http.Request) {
	key, _, ok := h.ready(w, r)
	if !ok {
		return
	}
	is, err := h.client.Issue(r.Context(), key, r.PathValue("ref"))
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, issueView{Issue: is, Prompt: forge.IssuePrompt("Linear", is)})
}

func (h linearHandlers) fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, linear.ErrBadRef):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, linear.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, linear.ErrBadKey):
		writeError(w, http.StatusConflict, err.Error())
	default:
		msg := err.Error()
		if len(msg) > maxIssueError {
			msg = msg[:maxIssueError]
		}
		writeError(w, http.StatusBadGateway, msg)
	}
}
