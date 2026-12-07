// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"testing"
)

func TestLinearSettings(t *testing.T) {
	s, _ := openTest(t)
	ctx := context.Background()
	if v, err := s.Linear(ctx); err != nil || v.Enabled || v.Team != "" {
		t.Fatalf("Linear() = %+v, %v; want off", v, err)
	}
	if err := s.SetLinear(ctx, LinearSettings{Enabled: true, Team: "ENG"}); err != nil {
		t.Fatal(err)
	}
	if v, err := s.Linear(ctx); err != nil || !v.Enabled || v.Team != "ENG" {
		t.Fatalf("Linear() = %+v, %v", v, err)
	}
	if err := s.SetLinear(ctx, LinearSettings{}); err != nil {
		t.Fatal(err)
	}
	if v, _ := s.Linear(ctx); v.Enabled || v.Team != "" {
		t.Fatalf("Linear() after off = %+v", v)
	}
}
