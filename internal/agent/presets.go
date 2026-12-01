// SPDX-License-Identifier: Apache-2.0

package agent

import "os/exec"

// Preset is a known agent CLI with a command that starts it on a task. The
// UI offers the presets whose program is installed as one-click choices.
type Preset struct {
	Name    string   `json:"name"`
	Label   string   `json:"label"`
	Command []string `json:"command"`
	Resume  []string `json:"resume,omitempty"`
	// Chat is true for a command that speaks ACP, which Tessaly shows as a
	// chat.
	Chat bool `json:"chat,omitempty"`
	// Install is the command that installs the program, shown when it is
	// missing. Tessaly never runs it.
	Install string `json:"install,omitempty"`
	// Path is where the program was found on the daemon's PATH, or empty.
	Path string `json:"path"`
}

// Presets lists the agent CLIs Tessaly knows. Chat presets come first: they
// speak ACP, some through a small adapter program the user installs.
// Terminal presets start the CLI's own interactive screen with the prompt as
// its first message.
var Presets = []Preset{
	{Name: "claude", Label: "Claude Code", Command: []string{"claude-agent-acp"}, Chat: true,
		Install: "npm install -g @agentclientprotocol/claude-agent-acp"},
	{Name: "codex", Label: "Codex CLI", Command: []string{"codex-acp"}, Chat: true,
		Install: "npm install -g @agentclientprotocol/codex-acp"},
	{Name: "gemini", Label: "Gemini CLI", Command: []string{"gemini", "--acp"}, Chat: true},
	{Name: "opencode", Label: "opencode", Command: []string{"opencode", "acp"}, Chat: true},

	{Name: "claude-terminal", Label: "Claude Code (terminal)", Command: []string{"claude", PromptPlaceholder}, Resume: []string{"claude", "--continue"}},
	{Name: "codex-terminal", Label: "Codex CLI (terminal)", Command: []string{"codex", PromptPlaceholder}, Resume: []string{"codex", "resume", "--last"}},
	{Name: "gemini-terminal", Label: "Gemini CLI (terminal)", Command: []string{"gemini", "--prompt-interactive", PromptPlaceholder}},
	{Name: "opencode-terminal", Label: "opencode (terminal)", Command: []string{"opencode", "--prompt", PromptPlaceholder}, Resume: []string{"opencode", "--continue"}},
	{Name: "aider", Label: "Aider", Command: []string{"aider", "--message-file", PromptFilePlaceholder}},
}

// Detect returns a copy of Presets with Path set for each program that
// lookPath finds. It never runs the programs. Pass nil to use exec.LookPath.
func Detect(lookPath func(string) (string, error)) []Preset {
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	out := make([]Preset, len(Presets))
	for i, p := range Presets {
		if path, err := lookPath(p.Command[0]); err == nil {
			p.Path = path
		}
		out[i] = p
	}
	return out
}
