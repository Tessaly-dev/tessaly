// SPDX-License-Identifier: Apache-2.0

package prices

import (
	"context"
	"math"
	"path/filepath"
	"testing"

	"github.com/tessaly-dev/tessaly/internal/config"
	"github.com/tessaly-dev/tessaly/internal/store"
)

func TestDefaultsAreValid(t *testing.T) {
	for m, p := range Defaults {
		if err := config.CheckPrice(m, p); err != nil {
			t.Error(err)
		}
		if p.Input == 0 || p.Output == 0 {
			t.Errorf("%s has no input or output price", m)
		}
	}
}

func TestFindUsesTheLongestMatch(t *testing.T) {
	list := []Entry{
		{Model: "claude-opus-5", Price: config.Price{Input: 5}},
		{Model: "claude-opus-5-5", Price: config.Price{Input: 4}},
	}
	for model, want := range map[string]float64{
		"claude-opus-5":          5,
		"claude-opus-5-5":        4,
		"claude-opus-5-5-202612": 4,
		"claude-opus-5-20260101": 5,
	} {
		p, ok := Find(list, model)
		if !ok || p.Input != want {
			t.Errorf("Find(%q) = %v %v, want %v", model, p.Input, ok, want)
		}
	}
	if _, ok := Find(list, "gpt-x"); ok {
		t.Error("found a price for an unknown model")
	}
}

func TestCost(t *testing.T) {
	p := config.Price{Input: 4, Output: 20, CacheRead: 0.2, CacheWrite: 5}
	got := Cost(p, Tokens{Input: 1_000_000, Output: 100_000, CacheRead: 1_000_000, CacheWrite: 200_000})
	if want := 4 + 2 + 0.2 + 1.0; math.Abs(got-want) > 1e-9 {
		t.Errorf("Cost = %v, want %v", got, want)
	}
}

func TestTableLayersConfigOverUIOverDefaults(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(ctx, filepath.Join(t.TempDir(), "tessaly.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	table := Table{Config: map[string]config.Price{"claude-sonnet-5-5": {Input: 9, Output: 9}}, Store: s}
	if err := s.SetPrice(ctx, "claude-opus-5-5", config.Price{Input: 1, Output: 2}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPrice(ctx, "claude-sonnet-5-5", config.Price{Input: 7, Output: 7}); err != nil {
		t.Fatal(err)
	}
	list, err := table.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	byModel := map[string]Entry{}
	for _, e := range list {
		byModel[e.Model] = e
	}
	if e := byModel["claude-opus-5-5"]; e.Source != SourceUI || e.Price.Input != 1 || !e.Default {
		t.Errorf("opus = %+v", e)
	}
	if e := byModel["claude-sonnet-5-5"]; e.Source != SourceConfig || e.Price.Input != 9 {
		t.Errorf("sonnet = %+v", e)
	}
	if e := byModel["claude-haiku-5-5"]; e.Source != SourceDefault {
		t.Errorf("haiku = %+v", e)
	}

	usd, ok := table.Estimate(ctx, "claude-opus-5-5", Tokens{Input: 1_000_000, Output: 1_000_000})
	if !ok || usd != 3 {
		t.Errorf("Estimate = %v %v, want 3", usd, ok)
	}
	if _, ok := table.Estimate(ctx, "unknown", Tokens{Input: 1}); ok {
		t.Error("estimated an unknown model")
	}
}
