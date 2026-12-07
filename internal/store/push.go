// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"fmt"
	"time"
)

// PushSubscription is one browser that gets push notifications.
type PushSubscription struct {
	ID       int64  `json:"id"`
	Endpoint string `json:"-"`
	P256DH   string `json:"-"`
	Auth     string `json:"-"`
	// Label names the browser for people, such as "Chrome on Android".
	Label     string    `json:"label"`
	CreatedAt time.Time `json:"createdAt"`
}

// pushKey is the settings row that holds the VAPID private key.
const pushKey = "push_vapid_key"

// PushKey returns the saved VAPID private key, or "" if there is none yet.
func (s *Store) PushKey(ctx context.Context) (string, error) {
	return s.setting(ctx, pushKey)
}

// SetPushKey saves the VAPID private key.
func (s *Store) SetPushKey(ctx context.Context, key string) error {
	return s.setSetting(ctx, pushKey, key)
}

// AddPushSubscription saves p, or updates the keys and label of the
// subscription with the same endpoint. It sets p.ID and p.CreatedAt.
func (s *Store) AddPushSubscription(ctx context.Context, p *PushSubscription) error {
	now := time.Now().UTC()
	var created string
	err := s.db.QueryRowContext(ctx, `INSERT INTO push_subscriptions (endpoint, p256dh, auth, label, created_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (endpoint) DO UPDATE SET p256dh = excluded.p256dh, auth = excluded.auth, label = excluded.label
		RETURNING id, created_at`,
		p.Endpoint, p.P256DH, p.Auth, p.Label, now.Format(time.RFC3339)).Scan(&p.ID, &created)
	if err != nil {
		return fmt.Errorf("add push subscription: %w", err)
	}
	p.CreatedAt, err = time.Parse(time.RFC3339, created)
	return err
}

// PushSubscriptions lists every subscription, oldest first.
func (s *Store) PushSubscriptions(ctx context.Context) ([]PushSubscription, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT id, endpoint, p256dh, auth, label, created_at FROM push_subscriptions ORDER BY id")
	if err != nil {
		return nil, fmt.Errorf("list push subscriptions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []PushSubscription{}
	for rows.Next() {
		var p PushSubscription
		var created string
		if err := rows.Scan(&p.ID, &p.Endpoint, &p.P256DH, &p.Auth, &p.Label, &created); err != nil {
			return nil, fmt.Errorf("read push subscription: %w", err)
		}
		if p.CreatedAt, err = time.Parse(time.RFC3339, created); err != nil {
			return nil, fmt.Errorf("read push subscription: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// DeletePushSubscription removes subscription id. It returns ErrNotFound if
// there is none.
func (s *Store) DeletePushSubscription(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, "DELETE FROM push_subscriptions WHERE id = ?", id)
	if err != nil {
		return fmt.Errorf("delete push subscription: %w", err)
	}
	return oneRow(res)
}

// DeletePushEndpoint removes the subscription for endpoint, if any. The
// sender calls it when the push service says the browser is gone.
func (s *Store) DeletePushEndpoint(ctx context.Context, endpoint string) error {
	if _, err := s.db.ExecContext(ctx, "DELETE FROM push_subscriptions WHERE endpoint = ?", endpoint); err != nil {
		return fmt.Errorf("delete push subscription: %w", err)
	}
	return nil
}
