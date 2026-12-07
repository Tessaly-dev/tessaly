// SPDX-License-Identifier: Apache-2.0

package server

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/tessaly-dev/tessaly/internal/forge"
)

func TestForgeError(t *testing.T) {
	for err, code := range map[error]int{
		fmt.Errorf("x: %w", forge.ErrBadRef):  http.StatusBadRequest,
		forge.ErrBadChange:                    http.StatusBadRequest,
		forge.ErrNoCLI:                        http.StatusConflict,
		forge.ErrUnsupported:                  http.StatusConflict,
		errors.New(strings.Repeat("é", 1000)): http.StatusBadGateway,
	} {
		rec := httptest.NewRecorder()
		forgeError(rec, err)
		if rec.Code != code {
			t.Errorf("%.20v: code %d, want %d", err, rec.Code, code)
		}
		// A long message is cut short, and never mid-character.
		if body := rec.Body.String(); len(body) > maxHostError+100 || !utf8.ValidString(body) {
			t.Errorf("body = %q", body)
		}
	}
}
