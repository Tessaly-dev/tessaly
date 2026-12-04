// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// Activity is one entry in a workspace's activity log.
type Activity struct {
	ID          int64             `json:"id"`
	WorkspaceID int64             `json:"workspaceId"`
	At          time.Time         `json:"at"`
	Kind        string            `json:"kind"`
	Summary     string            `json:"summary"`
	Data        map[string]string `json:"data,omitempty"`
}

// MaxActivity is how many entries one workspace keeps. Adding more drops
// the oldest.
const MaxActivity = 5000

// AddActivity stores a and sets its ID. It sets At if it is zero. It drops
// the workspace's oldest entries past MaxActivity.
func (s *Store) AddActivity(ctx context.Context, a *Activity) error {
	if a.At.IsZero() {
		a.At = time.Now().UTC()
	}
	data := a.Data
	if data == nil {
		data = map[string]string{}
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("add activity: %w", err)
	}
	res, err := s.db.ExecContext(ctx,
		"INSERT INTO activity (workspace_id, at, kind, summary, data) VALUES (?, ?, ?, ?, ?)",
		a.WorkspaceID, a.At.UTC().Format(time.RFC3339Nano), a.Kind, a.Summary, string(raw))
	if err != nil {
		return fmt.Errorf("add activity: %w", err)
	}
	if a.ID, err = res.LastInsertId(); err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx,
		`DELETE FROM activity WHERE workspace_id = ?1 AND id < (
			SELECT id FROM activity WHERE workspace_id = ?1 ORDER BY id DESC LIMIT 1 OFFSET ?2)`,
		a.WorkspaceID, MaxActivity-1)
	if err != nil {
		return fmt.Errorf("trim activity: %w", err)
	}
	return nil
}

// ActivityLog returns up to limit entries of workspace id, newest first.
// A before above 0 returns only entries with a smaller ID, for paging.
func (s *Store) ActivityLog(ctx context.Context, id, before int64, limit int) ([]Activity, error) {
	if before <= 0 {
		before = 1 << 62
	}
	rows, err := s.db.QueryContext(ctx,
		"SELECT id, workspace_id, at, kind, summary, data FROM activity WHERE workspace_id = ? AND id < ? ORDER BY id DESC LIMIT ?",
		id, before, limit)
	if err != nil {
		return nil, fmt.Errorf("list activity: %w", err)
	}
	defer func() { _ = rows.Close() }()

	list := []Activity{}
	for rows.Next() {
		var a Activity
		var at, raw string
		if err := rows.Scan(&a.ID, &a.WorkspaceID, &at, &a.Kind, &a.Summary, &raw); err != nil {
			return nil, err
		}
		if a.At, err = time.Parse(time.RFC3339Nano, at); err != nil {
			return nil, fmt.Errorf("activity %d: bad time: %w", a.ID, err)
		}
		if err := json.Unmarshal([]byte(raw), &a.Data); err != nil {
			return nil, fmt.Errorf("activity %d: bad data: %w", a.ID, err)
		}
		list = append(list, a)
	}
	return list, rows.Err()
}
