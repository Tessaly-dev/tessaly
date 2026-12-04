// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Agent is an agent CLI added in the UI. The caller checks it with
// config.CheckAgent before saving.
type Agent struct {
	Name    string
	Command []string
	Resume  []string
	// Chat is true for an agent that speaks ACP.
	Chat bool
}

// Agents returns the agents added in the UI, by name.
func (s *Store) Agents(ctx context.Context) ([]Agent, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT name, command, resume, chat FROM agents ORDER BY name")
	if err != nil {
		return nil, fmt.Errorf("list agents: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Agent
	for rows.Next() {
		a, err := scanAgent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// AgentByName returns one agent added in the UI, or ErrNotFound.
func (s *Store) AgentByName(ctx context.Context, name string) (Agent, error) {
	a, err := scanAgent(s.db.QueryRowContext(ctx, "SELECT name, command, resume, chat FROM agents WHERE name = ?", name))
	if errors.Is(err, sql.ErrNoRows) {
		return Agent{}, ErrNotFound
	}
	return a, err
}

// AddAgent saves a new agent. It returns ErrExists if the name is taken.
func (s *Store) AddAgent(ctx context.Context, a Agent) error {
	cmd, resume, err := agentJSON(a)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, err = s.db.ExecContext(ctx,
		"INSERT INTO agents (name, command, resume, chat, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)",
		a.Name, cmd, resume, a.Chat, now, now)
	if isUniqueViolation(err) {
		return ErrExists
	}
	if err != nil {
		return fmt.Errorf("add agent: %w", err)
	}
	return nil
}

// UpdateAgent replaces the commands of an agent. It returns ErrNotFound if
// there is no agent with that name.
func (s *Store) UpdateAgent(ctx context.Context, a Agent) error {
	cmd, resume, err := agentJSON(a)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, "UPDATE agents SET command = ?, resume = ?, chat = ?, updated_at = ? WHERE name = ?",
		cmd, resume, a.Chat, time.Now().UTC().Format(time.RFC3339), a.Name)
	if err != nil {
		return fmt.Errorf("update agent: %w", err)
	}
	return oneRow(res)
}

// DeleteAgent removes an agent. It returns ErrNotFound if there is none.
func (s *Store) DeleteAgent(ctx context.Context, name string) error {
	res, err := s.db.ExecContext(ctx, "DELETE FROM agents WHERE name = ?", name)
	if err != nil {
		return fmt.Errorf("delete agent: %w", err)
	}
	return oneRow(res)
}

func agentJSON(a Agent) (string, string, error) {
	resume := a.Resume
	if resume == nil {
		resume = []string{}
	}
	cmd, err := json.Marshal(a.Command)
	if err != nil {
		return "", "", err
	}
	r, err := json.Marshal(resume)
	if err != nil {
		return "", "", err
	}
	return string(cmd), string(r), nil
}

func scanAgent(row scanner) (Agent, error) {
	var a Agent
	var cmd, resume string
	if err := row.Scan(&a.Name, &cmd, &resume, &a.Chat); err != nil {
		return Agent{}, err
	}
	if err := json.Unmarshal([]byte(cmd), &a.Command); err != nil {
		return Agent{}, fmt.Errorf("agent %s: bad command: %w", a.Name, err)
	}
	if err := json.Unmarshal([]byte(resume), &a.Resume); err != nil {
		return Agent{}, fmt.Errorf("agent %s: bad resume: %w", a.Name, err)
	}
	if len(a.Resume) == 0 {
		a.Resume = nil
	}
	return a, nil
}
