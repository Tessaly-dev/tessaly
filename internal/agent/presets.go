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
	// Path is where the program was found on the daemon's PATH, or empty.
	Path string `json:"path"`
}

// Presets lists the agent CLIs Tessaly knows. Each command starts the CLI's
// interactive session with the prompt as its first message.
var Presets = []Preset{
	{Name: "claude", Label: "Claude Code", Command: []string{"claude", PromptPlaceholder}, Resume: []string{"claude", "--continue"}},
	{Name: "codex", Label: "Codex CLI", Command: []string{"codex", PromptPlaceholder}, Resume: []string{"codex", "resume", "--last"}},
	{Name: "gemini", Label: "Gemini CLI", Command: []string{"gemini", "--prompt-interactive", PromptPlaceholder}},
	{Name: "opencode", Label: "opencode", Command: []string{"opencode", "--prompt", PromptPlaceholder}, Resume: []string{"opencode", "--continue"}},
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
