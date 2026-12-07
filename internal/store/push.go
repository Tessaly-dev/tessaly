// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"database/sql"
	"errors"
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

// oldPushKey is the settings row where v0.4.0 nightlies kept the VAPID
// private key. The key now lives in the secret store.
const oldPushKey = "push_vapid_key"

// OldPushKey returns a VAPID private key left in the settings table by an
// older build, or "".
func (s *Store) OldPushKey(ctx context.Context) (string, error) {
	return s.setting(ctx, oldPushKey)
}

// DeleteOldPushKey removes that key, once it is in the secret store.
func (s *Store) DeleteOldPushKey(ctx context.Context) error {
	return s.setSetting(ctx, oldPushKey, "")
}

// MaxPushSubscriptions caps how many browsers get notifications. Each
// event posts to every one, so a stolen session must not be able to add
// thousands.
const MaxPushSubscriptions = 20

// ErrTooManyBrowsers means MaxPushSubscriptions browsers are subscribed.
var ErrTooManyBrowsers = fmt.Errorf("%d browsers get notifications already. Remove one first", MaxPushSubscriptions)

// AddPushSubscription saves p, or updates the keys and label of the
// subscription with the same endpoint. It sets p.ID and p.CreatedAt. It
// returns ErrTooManyBrowsers for a new endpoint once the cap is reached.
// The check and the insert are one statement, so two requests cannot both
// pass the cap.
func (s *Store) AddPushSubscription(ctx context.Context, p *PushSubscription) error {
	now := time.Now().UTC()
	var created string
	err := s.db.QueryRowContext(ctx, `INSERT INTO push_subscriptions (endpoint, p256dh, auth, label, created_at)
		SELECT ?, ?, ?, ?, ?
		WHERE (SELECT COUNT(*) FROM push_subscriptions) < ?
			OR EXISTS (SELECT 1 FROM push_subscriptions WHERE endpoint = ?)
		ON CONFLICT (endpoint) DO UPDATE SET p256dh = excluded.p256dh, auth = excluded.auth, label = excluded.label
		RETURNING id, created_at`,
		p.Endpoint, p.P256DH, p.Auth, p.Label, now.Format(time.RFC3339), MaxPushSubscriptions, p.Endpoint).Scan(&p.ID, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrTooManyBrowsers
	}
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
