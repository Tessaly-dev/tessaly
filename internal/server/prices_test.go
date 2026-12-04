// SPDX-License-Identifier: Apache-2.0

package server

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/tessaly-dev/tessaly/internal/prices"
)

func listPrices(t *testing.T, h http.Handler, c *creds) map[string]prices.Entry {
	t.Helper()
	rec := send(t, h, http.MethodGet, "/api/v1/prices", "", c, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list = %d: %s", rec.Code, rec.Body)
	}
	var list []prices.Entry
	if err := json.NewDecoder(rec.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	out := map[string]prices.Entry{}
	for _, e := range list {
		out[e.Model] = e
	}
	return out
}

func TestPricesFromUI(t *testing.T) {
	h := testHandler(t, testUI)
	c := signIn(t, h)

	got := listPrices(t, h, c)
	if got["claude-opus-5-5"].Source != "default" || got["from-config"].Source != "config" {
		t.Fatalf("sources = %+v, %+v", got["claude-opus-5-5"], got["from-config"])
	}

	// Change a built-in price, then go back to it.
	body := `{"input":3,"output":15,"cache_read":0.3,"cache_write":3.75}`
	if rec := send(t, h, http.MethodPut, "/api/v1/prices/claude-opus-5-5", body, c, nil); rec.Code != http.StatusOK {
		t.Fatalf("set = %d: %s", rec.Code, rec.Body)
	}
	e := listPrices(t, h, c)["claude-opus-5-5"]
	if e.Source != "ui" || e.Price.Input != 3 || !e.Default {
		t.Errorf("after set = %+v", e)
	}
	if rec := send(t, h, http.MethodDelete, "/api/v1/prices/claude-opus-5-5", "", c, nil); rec.Code != http.StatusOK {
		t.Fatalf("delete = %d: %s", rec.Code, rec.Body)
	}
	if e := listPrices(t, h, c)["claude-opus-5-5"]; e.Source != "default" || e.Price.Input != prices.Defaults["claude-opus-5-5"].Input {
		t.Errorf("after delete = %+v", e)
	}

	// A new model can be added and removed.
	if rec := send(t, h, http.MethodPut, "/api/v1/prices/my-model", body, c, nil); rec.Code != http.StatusOK {
		t.Fatalf("add = %d: %s", rec.Code, rec.Body)
	}
	if rec := send(t, h, http.MethodDelete, "/api/v1/prices/my-model", "", c, nil); rec.Code != http.StatusOK {
		t.Fatalf("remove = %d: %s", rec.Code, rec.Body)
	}
	if _, ok := listPrices(t, h, c)["my-model"]; ok {
		t.Error("my-model still listed")
	}
	if rec := send(t, h, http.MethodDelete, "/api/v1/prices/my-model", "", c, nil); rec.Code != http.StatusNotFound {
		t.Errorf("second delete = %d, want 404", rec.Code)
	}
}

func TestPricesRefused(t *testing.T) {
	h := testHandler(t, testUI)
	c := signIn(t, h)
	cases := []struct {
		model, body string
		want        int
	}{
		{"from-config", `{"input":1,"output":1,"cache_read":0,"cache_write":0}`, http.StatusConflict},
		{"bad%20name", `{"input":1,"output":1,"cache_read":0,"cache_write":0}`, http.StatusBadRequest},
		{"ok", `{"input":-1,"output":1,"cache_read":0,"cache_write":0}`, http.StatusBadRequest},
		{"ok", `{"input":1e9,"output":1,"cache_read":0,"cache_write":0}`, http.StatusBadRequest},
		{"ok", `{"input":1,"extra":1}`, http.StatusBadRequest},
	}
	for _, tc := range cases {
		if rec := send(t, h, http.MethodPut, "/api/v1/prices/"+tc.model, tc.body, c, nil); rec.Code != tc.want {
			t.Errorf("PUT %s %s = %d, want %d", tc.model, tc.body, rec.Code, tc.want)
		}
	}
	// Signed out callers get nothing.
	if rec := send(t, h, http.MethodGet, "/api/v1/prices", "", nil, nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("signed out = %d, want 401", rec.Code)
	}
}
