// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/tessaly-dev/tessaly/internal/updates"
)

func decodeStatus(t *testing.T, body []byte) updates.Status {
	t.Helper()
	var s updates.Status
	if err := json.Unmarshal(body, &s); err != nil {
		t.Fatalf("decode %s: %v", body, err)
	}
	return s
}

func TestUpdatesAPI(t *testing.T) {
	cfg := testConfig(t, testPort, testUI)
	h := Handler(cfg)

	if rec := send(t, h, http.MethodGet, "/api/v1/updates", "", nil, nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("signed out GET = %d, want 401", rec.Code)
	}
	c := signIn(t, h)

	rec := send(t, h, http.MethodGet, "/api/v1/updates", "", c, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET = %d: %s", rec.Code, rec.Body)
	}
	if s := decodeStatus(t, rec.Body.Bytes()); !s.Enabled || s.Channel != "stable" || s.Current != "v0.1.0" {
		t.Errorf("status = %+v, want enabled on stable", s)
	}

	rec = send(t, h, http.MethodPut, "/api/v1/updates", `{"enabled":false}`, c, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT off = %d: %s", rec.Code, rec.Body)
	}
	if s := decodeStatus(t, rec.Body.Bytes()); s.Enabled {
		t.Errorf("status after off = %+v, want disabled", s)
	}
	if on, _ := cfg.Store.UpdateCheck(context.Background()); on {
		t.Error("the off switch was not saved")
	}

	for _, body := range []string{`{}`, `{"enabled":"no"}`, `{"enabled":true,"url":"x"}`} {
		if rec := send(t, h, http.MethodPut, "/api/v1/updates", body, c, nil); rec.Code != http.StatusBadRequest {
			t.Errorf("PUT %s = %d, want 400", body, rec.Code)
		}
	}
}

func TestUpdatesAPILockedByConfig(t *testing.T) {
	cfg := testConfig(t, testPort, testUI)
	cfg.Updates = updates.New(updates.Options{Current: "v0.1.0", Off: true, Settings: cfg.Store})
	h := Handler(cfg)
	c := signIn(t, h)

	rec := send(t, h, http.MethodPut, "/api/v1/updates", `{"enabled":true}`, c, nil)
	if rec.Code != http.StatusConflict {
		t.Errorf("PUT on = %d, want 409", rec.Code)
	}
	rec = send(t, h, http.MethodGet, "/api/v1/updates", "", c, nil)
	if s := decodeStatus(t, rec.Body.Bytes()); !s.Locked || s.Enabled {
		t.Errorf("status = %+v, want locked and off", s)
	}
}
