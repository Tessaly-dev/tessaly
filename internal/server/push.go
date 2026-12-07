// SPDX-License-Identifier: Apache-2.0

package server

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/tessaly-dev/tessaly/internal/push"
	"github.com/tessaly-dev/tessaly/internal/store"
)

type pushHandlers struct {
	store    *store.Store
	notifier *push.Notifier
}

// pushStatus is what the notification settings show.
type pushStatus struct {
	// PublicKey is the VAPID key the browser subscribes with.
	PublicKey string                   `json:"publicKey"`
	Browsers  []store.PushSubscription `json:"browsers"`
}

// status returns the public key and the subscribed browsers.
func (h pushHandlers) status(w http.ResponseWriter, r *http.Request) {
	keys, err := h.notifier.Keys(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	subs, err := h.store.PushSubscriptions(r.Context())
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, pushStatus{PublicKey: keys.Public(), Browsers: subs})
}

// subscribe saves this browser's push subscription. It returns the saved
// browser, so the UI knows its ID.
func (h pushHandlers) subscribe(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Endpoint string `json:"endpoint"`
		Keys     struct {
			P256DH string `json:"p256dh"`
			Auth   string `json:"auth"`
		} `json:"keys"`
		Label string `json:"label"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if err := h.notifier.CheckEndpoint(body.Endpoint); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := push.CheckKeys(body.Keys.P256DH, body.Keys.Auth); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	label := strings.TrimSpace(body.Label)
	if label == "" || !utf8.ValidString(label) || len(label) > 100 {
		label = "Browser"
	}
	sub := store.PushSubscription{Endpoint: body.Endpoint, P256DH: body.Keys.P256DH, Auth: body.Keys.Auth, Label: label}
	err := h.store.AddPushSubscription(r.Context(), &sub)
	if errors.Is(err, store.ErrTooManyBrowsers) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sub)
}

// remove stops notifications to one browser.
func (h pushHandlers) remove(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad id")
		return
	}
	err = h.store.DeletePushSubscription(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "no such browser")
		return
	}
	if err != nil {
		serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// test sends a test notification to every subscribed browser.
func (h pushHandlers) test(w http.ResponseWriter, r *http.Request) {
	sent, err := h.notifier.Send(r.Context(), push.Message{
		Title: "Tessaly", Body: "Notifications work. You will hear from Tessaly when a workspace needs you.", Tag: "test",
	})
	if sent == 0 && err != nil {
		writeError(w, http.StatusBadGateway, "The push service did not take the test: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"sent": sent})
}
