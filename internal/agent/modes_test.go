// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"slices"
	"testing"
)

func TestWithMode(t *testing.T) {
	cases := []struct {
		argv []string
		mode string
		want []string
	}{
		{[]string{"claude", "fix it"}, AutoEdit, []string{"claude", "fix it", "--permission-mode", "acceptEdits"}},
		{[]string{"/usr/local/bin/claude", "--continue"}, FullAccess, []string{"/usr/local/bin/claude", "--continue", "--permission-mode", "bypassPermissions"}},
		{[]string{"claude", "x"}, Supervised, []string{"claude", "x", "--permission-mode", "default"}},
		{[]string{"codex", "resume", "--last"}, FullAccess, []string{"codex", "resume", "--last", "--dangerously-bypass-approvals-and-sandbox"}},
		{[]string{"gemini", "--prompt-interactive", "x"}, AutoEdit, []string{"gemini", "--prompt-interactive", "x", "--approval-mode", "auto_edit"}},
		// Flags go before "--", so they stay flags.
		{[]string{"claude", "--", "-x"}, AutoEdit, []string{"claude", "--permission-mode", "acceptEdits", "--", "-x"}},
		// Aider only has a flag for full access.
		{[]string{"aider", "--message-file", "f"}, AutoEdit, []string{"aider", "--message-file", "f"}},
		{[]string{"aider"}, FullAccess, []string{"aider", "--yes-always"}},
		// Unknown programs and modes leave argv alone.
		{[]string{"opencode", "--prompt", "x"}, FullAccess, []string{"opencode", "--prompt", "x"}},
		{[]string{"claude"}, "bogus", []string{"claude"}},
		{nil, FullAccess, nil},
	}
	for _, c := range cases {
		if got := WithMode(c.argv, c.mode); !slices.Equal(got, c.want) {
			t.Errorf("WithMode(%q, %q) = %q, want %q", c.argv, c.mode, got, c.want)
		}
	}
}

func TestWithModeKeepsInput(t *testing.T) {
	argv := []string{"claude", "--", "x"}
	_ = WithMode(argv, FullAccess)
	if !slices.Equal(argv, []string{"claude", "--", "x"}) {
		t.Fatalf("WithMode changed its input: %q", argv)
	}
}

func TestModes(t *testing.T) {
	for _, m := range Modes {
		if !ValidMode(m) {
			t.Errorf("ValidMode(%q) = false", m)
		}
	}
	if ValidMode("") || ValidMode("yolo") {
		t.Error("ValidMode accepts an unknown mode")
	}
	if !KnowsModes([]string{"/opt/bin/codex"}) || KnowsModes([]string{"opencode"}) || KnowsModes(nil) {
		t.Error("KnowsModes is wrong")
	}
}
