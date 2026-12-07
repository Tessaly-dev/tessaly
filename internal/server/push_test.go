// SPDX-License-Identifier: Apache-2.0

package server

import (
	"crypto/ecdh"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

func TestPushBrowsers(t *testing.T) {
	h := testHandler(t, testUI)
	c := signIn(t, h)

	rec := send(t, h, http.MethodGet, "/api/v1/push", "", c, nil)
	var status struct {
		PublicKey string `json:"publicKey"`
		Browsers  []struct {
			ID    int64  `json:"id"`
			Label string `json:"label"`
		} `json:"browsers"`
	}
	if rec.Code != http.StatusOK || json.NewDecoder(rec.Body).Decode(&status) != nil || status.PublicKey == "" || len(status.Browsers) != 0 {
		t.Fatalf("status = %d: %+v", rec.Code, status)
	}

	key, _ := ecdh.P256().GenerateKey(nil)
	p256dh := base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes())
	auth := base64.RawURLEncoding.EncodeToString([]byte("0123456789abcdef"))
	sub := func(endpoint, p256dh, auth string) string {
		return `{"endpoint":"` + endpoint + `","keys":{"p256dh":"` + p256dh + `","auth":"` + auth + `"},"label":"Firefox on Linux"}`
	}

	// Only known push services and real keys are taken.
	for name, body := range map[string]string{
		"other host": sub("https://evil.example/push", p256dh, auth),
		"plain http": sub("http://fcm.googleapis.com/fcm/send/x", p256dh, auth),
		"bad key":    sub("https://fcm.googleapis.com/fcm/send/x", "AAAA", auth),
		"bad auth":   sub("https://fcm.googleapis.com/fcm/send/x", p256dh, "AAAA"),
	} {
		if rec := send(t, h, http.MethodPost, "/api/v1/push/browsers", body, c, nil); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: code %d, want 400", name, rec.Code)
		}
	}

	rec = send(t, h, http.MethodPost, "/api/v1/push/browsers", sub("https://fcm.googleapis.com/fcm/send/x", p256dh, auth), c, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("subscribe = %d: %s", rec.Code, rec.Body)
	}
	// The endpoint and keys never leave the daemon.
	if strings.Contains(rec.Body.String(), "fcm") || strings.Contains(rec.Body.String(), p256dh) {
		t.Errorf("reply leaks the subscription: %s", rec.Body)
	}
	rec = send(t, h, http.MethodGet, "/api/v1/push", "", c, nil)
	_ = json.NewDecoder(rec.Body).Decode(&status)
	if len(status.Browsers) != 1 || status.Browsers[0].Label != "Firefox on Linux" {
		t.Fatalf("browsers = %+v", status.Browsers)
	}

	id := status.Browsers[0].ID
	path := "/api/v1/push/browsers/" + strconv.FormatInt(id, 10)
	if rec := send(t, h, http.MethodDelete, path, "", c, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("remove = %d", rec.Code)
	}
	if rec := send(t, h, http.MethodDelete, path, "", c, nil); rec.Code != http.StatusNotFound {
		t.Errorf("remove again = %d, want 404", rec.Code)
	}

	// With no browsers, a test sends nothing.
	rec = send(t, h, http.MethodPost, "/api/v1/push/test", "", c, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"sent":0`) {
		t.Errorf("test = %d: %s", rec.Code, rec.Body)
	}
}

func TestPushNeedsSignIn(t *testing.T) {
	h := testHandler(t, testUI)
	if rec := send(t, h, http.MethodGet, "/api/v1/push", "", nil, nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("code = %d, want 401", rec.Code)
	}
}
