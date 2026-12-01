// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"testing"
)

func TestActivityLogPagesAndTrims(t *testing.T) {
	s, _ := openTest(t)
	ctx := context.Background()
	repo, err := s.AddRepo(ctx, "app", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var ids [2]int64
	for i, slug := range []string{"a", "b"} {
		ws := Workspace{RepoID: repo.ID, Slug: slug, Branch: "tess/" + slug, Base: "x", Path: t.TempDir(), State: "ready"}
		if err := s.AddWorkspace(ctx, &ws); err != nil {
			t.Fatal(err)
		}
		ids[i] = ws.ID
	}
	other := Activity{WorkspaceID: ids[1], Kind: "agent.started", Summary: "other"}
	if err := s.AddActivity(ctx, &other); err != nil {
		t.Fatal(err)
	}
	var last Activity
	for i := range MaxActivity + 3 {
		last = Activity{WorkspaceID: ids[0], Kind: "agent.waiting", Summary: "quiet", Data: map[string]string{"n": string(rune('a' + i%26))}}
		if err := s.AddActivity(ctx, &last); err != nil {
			t.Fatal(err)
		}
	}

	page, err := s.ActivityLog(ctx, ids[0], 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(page) != 10 || page[0].ID != last.ID || page[0].Data["n"] == "" || page[0].At.IsZero() {
		t.Fatalf("first page = %+v", page[0])
	}
	next, _ := s.ActivityLog(ctx, ids[0], page[9].ID, 10)
	if len(next) != 10 || next[0].ID != page[9].ID-1 {
		t.Errorf("second page starts at %d, want %d", next[0].ID, page[9].ID-1)
	}

	var n int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM activity WHERE workspace_id = ?", ids[0]).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != MaxActivity {
		t.Errorf("kept %d entries, want %d", n, MaxActivity)
	}
	// Trimming one workspace leaves the others alone.
	if got, _ := s.ActivityLog(ctx, ids[1], 0, 10); len(got) != 1 {
		t.Errorf("other workspace has %d entries, want 1", len(got))
	}
}
