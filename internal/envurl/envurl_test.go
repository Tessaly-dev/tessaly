// SPDX-License-Identifier: Apache-2.0

package envurl

import (
	"strings"
	"testing"
)

func TestGet(t *testing.T) {
	const name = "TESSALY_TEST_URL"
	for raw, wantErr := range map[string]string{
		"":                               "",
		"https://example.com/releases":   "",
		"http://127.0.0.1:9000/releases": "",
		"http://localhost:9000/r":        "",
		"http://example.com/releases":    "https",
		"http://127.0.0.1.evil.example/": "https",
		"file:///etc/passwd":             name,
		"not a url":                      "not a URL",
	} {
		t.Setenv(name, raw)
		u, err := Get(name)
		if wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), wantErr) {
				t.Errorf("Get(%q) err = %v, want %q", raw, err, wantErr)
			}
			continue
		}
		if err != nil || (raw == "") != (u == nil) || (u != nil && u.String() != raw) {
			t.Errorf("Get(%q) = %v, %v", raw, u, err)
		}
	}
}
