// SPDX-License-Identifier: Apache-2.0

package server

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/tessaly-dev/tessaly/internal/forge"
	"github.com/tessaly-dev/tessaly/internal/store"
)

// maxHostError caps the message a failed code host or tracker call returns.
const maxHostError = 500

// findRepo loads the repo named by the {id} path value, or replies 404.
func findRepo(w http.ResponseWriter, r *http.Request, s *store.Store) (store.Repo, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err == nil {
		repo, err := s.Repo(r.Context(), id)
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

// forgeError replies to a failed code host call: 400 for a bad reference,
// 409 when the host or its CLI is missing, and 502 with the host's own
// message, cut short, for the rest.
func forgeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, forge.ErrBadRef), errors.Is(err, forge.ErrBadChange):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, forge.ErrUnsupported), errors.Is(err, forge.ErrNoCLI):
		writeError(w, http.StatusConflict, err.Error())
	default:
		hostError(w, err)
	}
}

// hostError replies 502 with an outside service's message, cut short.
func hostError(w http.ResponseWriter, err error) {
	writeError(w, http.StatusBadGateway, truncate(err.Error(), maxHostError))
}
