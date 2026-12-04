// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func TestAgentsCRUD(t *testing.T) {
	s, _ := openTest(t)
	ctx := context.Background()

	if list, err := s.Agents(ctx); err != nil || len(list) != 0 {
		t.Fatalf("Agents = %v, %v, want none", list, err)
	}
	claude := Agent{Name: "claude", Command: []string{"claude", "{prompt}"}, Resume: []string{"claude", "--continue"}}
	if err := s.AddAgent(ctx, claude); err != nil {
		t.Fatal(err)
	}
	if err := s.AddAgent(ctx, Agent{Name: "aider", Command: []string{"aider"}}); err != nil {
		t.Fatal(err)
	}
	if err := s.AddAgent(ctx, claude); !errors.Is(err, ErrExists) {
		t.Errorf("second AddAgent = %v, want ErrExists", err)
	}

	list, err := s.Agents(ctx)
	if err != nil || len(list) != 2 || list[0].Name != "aider" || list[1].Name != "claude" {
		t.Fatalf("Agents = %+v, %v, want aider then claude", list, err)
	}
	if list[0].Resume != nil {
		t.Errorf("aider resume = %q, want nil", list[0].Resume)
	}
	if !slices.Equal(list[1].Resume, claude.Resume) {
		t.Errorf("claude resume = %q", list[1].Resume)
	}

	claude.Command = []string{"claude", "--model", "opus", "{prompt}"}
	claude.Resume = nil
	if err := s.UpdateAgent(ctx, claude); err != nil {
		t.Fatal(err)
	}
	got, err := s.AgentByName(ctx, "claude")
	if err != nil || !slices.Equal(got.Command, claude.Command) || got.Resume != nil {
		t.Errorf("AgentByName = %+v, %v", got, err)
	}
	if got.Chat {
		t.Error("a new agent should not be a chat agent")
	}
	claude.Chat = true
	if err := s.UpdateAgent(ctx, claude); err != nil {
		t.Fatal(err)
	}
	if got, err := s.AgentByName(ctx, "claude"); err != nil || !got.Chat {
		t.Errorf("Chat after update = %+v, %v, want true", got, err)
	}
	if err := s.UpdateAgent(ctx, Agent{Name: "nope", Command: []string{"x"}}); !errors.Is(err, ErrNotFound) {
		t.Errorf("UpdateAgent missing = %v, want ErrNotFound", err)
	}

	if err := s.DeleteAgent(ctx, "claude"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteAgent(ctx, "claude"); !errors.Is(err, ErrNotFound) {
		t.Errorf("second DeleteAgent = %v, want ErrNotFound", err)
	}
	if _, err := s.AgentByName(ctx, "claude"); !errors.Is(err, ErrNotFound) {
		t.Errorf("AgentByName after delete = %v, want ErrNotFound", err)
	}
}
