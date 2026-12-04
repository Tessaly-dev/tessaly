// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"fmt"
	"time"

	"github.com/tessaly-dev/tessaly/internal/config"
)

// Prices returns the token prices set in the UI, by model. The caller
// checks each one with config.CheckPrice before saving.
func (s *Store) Prices(ctx context.Context) (map[string]config.Price, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT model, input, output, cache_read, cache_write FROM prices")
	if err != nil {
		return nil, fmt.Errorf("list prices: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]config.Price{}
	for rows.Next() {
		var model string
		var p config.Price
		if err := rows.Scan(&model, &p.Input, &p.Output, &p.CacheRead, &p.CacheWrite); err != nil {
			return nil, fmt.Errorf("read price: %w", err)
		}
		out[model] = p
	}
	return out, rows.Err()
}

// SetPrice saves the prices of a model, replacing any it had.
func (s *Store) SetPrice(ctx context.Context, model string, p config.Price) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO prices (model, input, output, cache_read, cache_write, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (model) DO UPDATE SET input = excluded.input, output = excluded.output,
			cache_read = excluded.cache_read, cache_write = excluded.cache_write, updated_at = excluded.updated_at`,
		model, p.Input, p.Output, p.CacheRead, p.CacheWrite, time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		return fmt.Errorf("set price: %w", err)
	}
	return nil
}

// DeletePrice removes the prices set in the UI for a model. It returns
// ErrNotFound if there are none.
func (s *Store) DeletePrice(ctx context.Context, model string) error {
	res, err := s.db.ExecContext(ctx, "DELETE FROM prices WHERE model = ?", model)
	if err != nil {
		return fmt.Errorf("delete price: %w", err)
	}
	return oneRow(res)
}
