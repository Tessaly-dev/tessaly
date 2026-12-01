// SPDX-License-Identifier: Apache-2.0

// Package prices estimates what an agent's turn cost in US dollars. It
// keeps a table of token prices per model: built-in defaults, prices set
// in Settings, and prices from config.toml, which win. Agents report
// tokens, not dollars, so every figure here is an estimate.
package prices

import (
	"context"
	"sort"
	"strings"

	"github.com/tessaly-dev/tessaly/internal/config"
	"github.com/tessaly-dev/tessaly/internal/store"
)

// Defaults are the list prices in US dollars per million tokens when this
// release was made. Cache writes use the 5 minute rate.
var Defaults = map[string]config.Price{
	"claude-fable-5-2":  {Input: 8, Output: 40, CacheRead: 0.2, CacheWrite: 10},
	"claude-fable-5-1":  {Input: 10, Output: 50, CacheRead: 0.25, CacheWrite: 12.5},
	"claude-fable-5":    {Input: 10, Output: 50, CacheRead: 1, CacheWrite: 12.5},
	"claude-opus-5-5":   {Input: 4, Output: 20, CacheRead: 0.2, CacheWrite: 5},
	"claude-opus-5":     {Input: 5, Output: 25, CacheRead: 0.5, CacheWrite: 6.25},
	"claude-opus-4-8":   {Input: 5, Output: 25, CacheRead: 0.5, CacheWrite: 6.25},
	"claude-opus-4-7":   {Input: 5, Output: 25, CacheRead: 0.5, CacheWrite: 6.25},
	"claude-opus-4-6":   {Input: 5, Output: 25, CacheRead: 0.5, CacheWrite: 6.25},
	"claude-sonnet-5-5": {Input: 2, Output: 10, CacheRead: 0.1, CacheWrite: 2.5},
	"claude-sonnet-5":   {Input: 2, Output: 10, CacheRead: 0.2, CacheWrite: 2.5},
	"claude-sonnet-4-6": {Input: 3, Output: 15, CacheRead: 0.3, CacheWrite: 3.75},
	"claude-haiku-5-5":  {Input: 0.1, Output: 0.5, CacheRead: 0.01, CacheWrite: 0.125},
	"claude-haiku-4-5":  {Input: 1, Output: 5, CacheRead: 0.1, CacheWrite: 1.25},
}

// Where a price comes from.
const (
	SourceDefault = "default"
	SourceUI      = "ui"
	SourceConfig  = "config"
)

// Entry is one row of the price table.
type Entry struct {
	Model string       `json:"model"`
	Price config.Price `json:"price"`
	// Source is "default", "ui" or "config". Config prices change only in
	// config.toml.
	Source string `json:"source"`
	// Default is true when the model has a built-in price, so removing a
	// UI price goes back to it.
	Default bool `json:"default"`
}

// Tokens are the token counts of one turn.
type Tokens struct {
	Input, Output, CacheRead, CacheWrite int64
}

// Table is the price table. Every read goes to the store, so changes in
// Settings apply at once.
type Table struct {
	Config map[string]config.Price
	Store  *store.Store
}

// List returns every price, sorted by model.
func (t Table) List(ctx context.Context) ([]Entry, error) {
	saved, err := t.Store.Prices(ctx)
	if err != nil {
		return nil, err
	}
	rows := map[string]Entry{}
	for m, p := range Defaults {
		rows[m] = Entry{Model: m, Price: p, Source: SourceDefault, Default: true}
	}
	for m, p := range saved {
		_, def := Defaults[m]
		rows[m] = Entry{Model: m, Price: p, Source: SourceUI, Default: def}
	}
	for m, p := range t.Config {
		_, def := Defaults[m]
		rows[m] = Entry{Model: m, Price: p, Source: SourceConfig, Default: def}
	}
	out := make([]Entry, 0, len(rows))
	for _, e := range rows {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Model < out[j].Model })
	return out, nil
}

// Find returns the price for model: the longest table entry that model
// starts with, so "claude-opus-4-8" also prices "claude-opus-4-8-20260101".
func Find(list []Entry, model string) (config.Price, bool) {
	var best Entry
	found := false
	for _, e := range list {
		if strings.HasPrefix(model, e.Model) && (!found || len(e.Model) > len(best.Model)) {
			best, found = e, true
		}
	}
	return best.Price, found
}

// Cost is what n tokens cost at p, in US dollars.
func Cost(p config.Price, n Tokens) float64 {
	return (float64(n.Input)*p.Input + float64(n.Output)*p.Output +
		float64(n.CacheRead)*p.CacheRead + float64(n.CacheWrite)*p.CacheWrite) / 1e6
}

// Estimate prices n tokens of model with the current table. It reports
// false when the model has no price.
func (t Table) Estimate(ctx context.Context, model string, n Tokens) (float64, bool) {
	list, err := t.List(ctx)
	if err != nil {
		return 0, false
	}
	p, ok := Find(list, model)
	if !ok {
		return 0, false
	}
	return Cost(p, n), true
}
