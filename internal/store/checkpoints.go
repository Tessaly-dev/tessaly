// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Checkpoint is a snapshot of a workspace's files.
type Checkpoint struct {
	ID          int64     `json:"id"`
	WorkspaceID int64     `json:"workspaceId"`
	At          time.Time `json:"at"`
	// Reason says what took it, such as "turn" or "before restore".
	Reason string `json:"reason"`
	Commit string `json:"commit"`
	Tree   string `json:"-"`
	// Files, Added and Removed count the changes since the checkpoint
	// before it.
	Files   int `json:"files"`
	Added   int `json:"added"`
	Removed int `json:"removed"`
}

const checkpointCols = "id, workspace_id, at, reason, commit_sha, tree, files, added, removed"

// AddCheckpoint stores c and sets its ID and At.
func (s *Store) AddCheckpoint(ctx context.Context, c *Checkpoint) error {
	c.At = time.Now().UTC()
	res, err := s.db.ExecContext(ctx,
		"INSERT INTO checkpoints (workspace_id, at, reason, commit_sha, tree, files, added, removed) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
		c.WorkspaceID, c.At.Format(time.RFC3339Nano), c.Reason, c.Commit, c.Tree, c.Files, c.Added, c.Removed)
	if err != nil {
		return fmt.Errorf("add checkpoint: %w", err)
	}
	c.ID, err = res.LastInsertId()
	return err
}

// Checkpoint returns checkpoint id of workspace ws, or ErrNotFound.
func (s *Store) Checkpoint(ctx context.Context, ws, id int64) (Checkpoint, error) {
	row := s.db.QueryRowContext(ctx, "SELECT "+checkpointCols+" FROM checkpoints WHERE workspace_id = ? AND id = ?", ws, id)
	c, err := scanCheckpoint(row)
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNotFound
	}
	return c, err
}

// LatestCheckpoint returns the newest checkpoint of workspace ws, or
// ErrNotFound.
func (s *Store) LatestCheckpoint(ctx context.Context, ws int64) (Checkpoint, error) {
	row := s.db.QueryRowContext(ctx, "SELECT "+checkpointCols+" FROM checkpoints WHERE workspace_id = ? ORDER BY id DESC LIMIT 1", ws)
	c, err := scanCheckpoint(row)
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNotFound
	}
	return c, err
}

// Checkpoints returns every checkpoint of workspace ws, newest first.
func (s *Store) Checkpoints(ctx context.Context, ws int64) ([]Checkpoint, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+checkpointCols+" FROM checkpoints WHERE workspace_id = ? ORDER BY id DESC", ws)
	if err != nil {
		return nil, fmt.Errorf("list checkpoints: %w", err)
	}
	defer func() { _ = rows.Close() }()
	list := []Checkpoint{}
	for rows.Next() {
		c, err := scanCheckpoint(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, c)
	}
	return list, rows.Err()
}

// DeleteCheckpoint removes checkpoint id.
func (s *Store) DeleteCheckpoint(ctx context.Context, id int64) error {
	if _, err := s.db.ExecContext(ctx, "DELETE FROM checkpoints WHERE id = ?", id); err != nil {
		return fmt.Errorf("delete checkpoint: %w", err)
	}
	return nil
}

func scanCheckpoint(sc scanner) (Checkpoint, error) {
	var c Checkpoint
	var at string
	if err := sc.Scan(&c.ID, &c.WorkspaceID, &at, &c.Reason, &c.Commit, &c.Tree, &c.Files, &c.Added, &c.Removed); err != nil {
		return Checkpoint{}, err
	}
	t, err := time.Parse(time.RFC3339Nano, at)
	if err != nil {
		return Checkpoint{}, fmt.Errorf("checkpoint %d: bad time: %w", c.ID, err)
	}
	c.At = t
	return c, nil
}
