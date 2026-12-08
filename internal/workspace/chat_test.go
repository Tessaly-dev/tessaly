// SPDX-License-Identifier: Apache-2.0

package workspace

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tessaly-dev/tessaly/internal/chat"
)

// buildFakeACP builds the scripted ACP agent the tests talk to.
func buildFakeACP(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "fakeacp")
	if out, err := exec.Command("go", "build", "-o", bin, "../chat/fakeacp").CombinedOutput(); err != nil {
		t.Fatalf("build fakeacp: %v: %s", err, out)
	}
	return bin
}

func TestStartChat(t *testing.T) {
	m, repo := setup(t)
	agent := buildFakeACP(t)
	ctx := context.Background()
	ws, err := m.Create(ctx, repo, "chat")
	if err != nil {
		t.Fatal(err)
	}
	ws, err = m.StartChat(ctx, ws, "fake", []string{agent}, "please ask first")
	if err != nil {
		t.Fatal(err)
	}
	if !ws.Chat || ws.State != string(Running) {
		t.Fatalf("workspace = %+v, want a running chat", ws)
	}
	if m.Process(ws.ID) != nil || m.Chat(ws.ID) == nil {
		t.Fatal("a chat run must have a chat and no terminal")
	}

	deadline := time.Now().Add(10 * time.Second)
	for !m.Approval(ws.ID) {
		if time.Now().After(deadline) {
			t.Fatal("no permission request")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !m.Waiting(ws.ID) {
		t.Error("a permission request should count as waiting")
	}

	if err := m.Stop(ctx, ws.ID); err != nil {
		t.Fatal(err)
	}
	got := waitExited(t, m, ws.ID)
	if got.Ended != EndStopped || !got.Chat {
		t.Errorf("after stop: %+v", got)
	}
	items, sid, err := chat.ReadLog(m.ChatLogPath(ws.ID))
	if err != nil || sid == "" || len(items) == 0 {
		t.Fatalf("chat log: %d items, session %q, %v", len(items), sid, err)
	}
	if info, err := os.Stat(m.ChatLogPath(ws.ID)); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("chat log mode = %v, %v", info, err)
	}

	// A terminal run afterwards clears the chat flag.
	if ws, err = m.Start(ctx, got, "test", []string{"true"}, ""); err != nil || ws.Chat {
		t.Fatalf("terminal start: %+v, %v", ws, err)
	}
	waitExited(t, m, ws.ID)
}

func TestPermissionModeReachesTheAgent(t *testing.T) {
	m, repo := setup(t)
	fake := buildFakeACP(t)
	ctx := context.Background()

	// A chat agent in full access gets its request answered for it.
	ws, err := m.Create(ctx, repo, "full")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetPermissionMode(ctx, ws.ID, "bogus"); !errors.Is(err, ErrBadMode) {
		t.Fatalf("bad mode: err = %v", err)
	}
	if ws, err = m.SetPermissionMode(ctx, ws.ID, "full"); err != nil || ws.PermissionMode != "full" {
		t.Fatalf("set mode: %+v, %v", ws, err)
	}
	ws, err = m.StartChat(ctx, ws, "fake", []string{fake}, "please ask first")
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		items, _, _ := chat.ReadLog(m.ChatLogPath(ws.ID))
		if len(items) > 0 && items[len(items)-1].Text == "All 12 tests pass." {
			break
		}
		if m.Approval(ws.ID) || time.Now().After(deadline) {
			t.Fatal("the agent waited for an answer in full access")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := m.Stop(ctx, ws.ID); err != nil {
		t.Fatal(err)
	}
	waitExited(t, m, ws.ID)

	// A terminal agent gets the mode as flags.
	bin := t.TempDir()
	claude := filepath.Join(bin, "claude")
	if err := os.WriteFile(claude, []byte("#!/bin/sh\necho \"$@\" > args.txt\n"), 0o700); err != nil { // #nosec G306 -- a test script must be executable.
		t.Fatal(err)
	}
	ws, err = m.Create(ctx, repo, "edits")
	if err != nil {
		t.Fatal(err)
	}
	if ws, err = m.SetPermissionMode(ctx, ws.ID, "auto-edit"); err != nil {
		t.Fatal(err)
	}
	if ws, err = m.Start(ctx, ws, "claude", []string{claude, "fix it"}, ""); err != nil {
		t.Fatal(err)
	}
	waitExited(t, m, ws.ID)
	args, err := os.ReadFile(filepath.Join(ws.Path, "args.txt"))
	if err != nil || !strings.Contains(string(args), "fix it --permission-mode acceptEdits") {
		t.Fatalf("args = %q, %v", args, err)
	}
}
