// SPDX-License-Identifier: Apache-2.0

package server

import (
	"errors"
	"net/http"

	"github.com/tessaly-dev/tessaly/internal/config"
	"github.com/tessaly-dev/tessaly/internal/prices"
	"github.com/tessaly-dev/tessaly/internal/store"
)

// priceHandlers serve the token price table that Settings shows and edits.
type priceHandlers struct {
	table prices.Table
}

func (h priceHandlers) list(w http.ResponseWriter, r *http.Request) {
	list, err := h.table.List(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// set saves the prices of a model from the UI. Prices from config.toml
// change only there.
func (h priceHandlers) set(w http.ResponseWriter, r *http.Request) {
	model := r.PathValue("model")
	var p config.Price
	if !readJSON(w, r, &p) {
		return
	}
	if err := config.CheckPrice(model, p); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, ok := h.table.Config[model]; ok {
		writeError(w, http.StatusConflict, "this price is set in config.toml, so change it there")
		return
	}
	if err := h.table.Store.SetPrice(r.Context(), model, p); err != nil {
		serverError(w, err)
		return
	}
	h.list(w, r)
}

// remove deletes the UI prices of a model. A model with a built-in price
// goes back to it.
func (h priceHandlers) remove(w http.ResponseWriter, r *http.Request) {
	err := h.table.Store.DeletePrice(r.Context(), r.PathValue("model"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "no price set in Settings for this model")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	h.list(w, r)
}
