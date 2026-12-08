// SPDX-License-Identifier: Apache-2.0

package agent

import (
	"path/filepath"
	"slices"
)

// Permission modes say how much an agent may do without asking you.
const (
	// Supervised asks you before every change and command.
	Supervised = "supervised"
	// AutoEdit lets the agent read and edit files in its worktree without
	// asking. It still asks before it runs commands or fetches the web.
	AutoEdit = "auto-edit"
	// FullAccess lets the agent do anything without asking. Turning it on
	// needs a fresh passkey check.
	FullAccess = "full"
)

// Modes lists the permission modes, from the most careful.
var Modes = []string{Supervised, AutoEdit, FullAccess}

// ValidMode reports whether mode is one of Modes.
func ValidMode(mode string) bool { return slices.Contains(Modes, mode) }

// modeFlags holds the flags that put a terminal agent CLI in each mode,
// keyed by the program's file name. Programs missing here pick their own
// permissions.
var modeFlags = map[string]map[string][]string{
	"claude": {
		Supervised: {"--permission-mode", "default"},
		AutoEdit:   {"--permission-mode", "acceptEdits"},
		FullAccess: {"--permission-mode", "bypassPermissions"},
	},
	"codex": {
		Supervised: {"--sandbox", "read-only", "--ask-for-approval", "on-request"},
		AutoEdit:   {"--sandbox", "workspace-write", "--ask-for-approval", "on-request"},
		FullAccess: {"--dangerously-bypass-approvals-and-sandbox"},
	},
	"gemini": {
		Supervised: {"--approval-mode", "default"},
		AutoEdit:   {"--approval-mode", "auto_edit"},
		FullAccess: {"--approval-mode", "yolo"},
	},
	"aider": {
		FullAccess: {"--yes-always"},
	},
}

// KnowsModes reports whether Tessaly can set the permission mode of the
// terminal agent that argv starts.
func KnowsModes(argv []string) bool {
	return len(argv) > 0 && modeFlags[filepath.Base(argv[0])] != nil
}

// WithMode returns argv with the flags that put a known terminal agent in
// mode. The flags go before a "--" argument if there is one, else at the
// end, so they never land inside a subcommand's own arguments by accident.
// For an unknown program, or a mode it has no flags for, argv comes back
// unchanged.
func WithMode(argv []string, mode string) []string {
	if len(argv) == 0 {
		return argv
	}
	flags := modeFlags[filepath.Base(argv[0])][mode]
	if len(flags) == 0 {
		return argv
	}
	at := slices.Index(argv, "--")
	if at < 0 {
		at = len(argv)
	}
	out := make([]string, 0, len(argv)+len(flags))
	out = append(out, argv[:at]...)
	out = append(out, flags...)
	return append(out, argv[at:]...)
}
