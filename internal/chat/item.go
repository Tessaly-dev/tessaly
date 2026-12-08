// SPDX-License-Identifier: Apache-2.0

package chat

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

// Caps on what one item keeps. Text past them is cut, and the item says so.
const (
	MaxText   = 256 << 10 // a message or thought
	MaxOutput = 64 << 10  // a tool's output, keeping the end
	MaxDiff   = 256 << 10 // one side of one diff
	maxTitle  = 500
	maxDiffs  = 50
	maxPaths  = 50
	maxPlan   = 100
	maxOpts   = 10
)

// Item kinds.
const (
	KindUser    = "user"    // a message you sent
	KindAgent   = "agent"   // the agent's reply, as Markdown text
	KindThought = "thought" // the agent thinking out loud
	KindTool    = "tool"    // a tool call, such as a read, an edit or a command
	KindPlan    = "plan"    // the agent's to-do list
	KindAsk     = "ask"     // the agent asks permission
	KindNotice  = "notice"  // a line from Tessaly, such as an error
)

// Item is one entry in a chat. Every field holds plain text: the UI renders
// it as text or through a fixed Markdown subset, never as HTML.
type Item struct {
	ID   string    `json:"id"`
	Kind string    `json:"kind"`
	Time time.Time `json:"time"`
	Text string    `json:"text,omitempty"`
	// Cut is true when Text or Output went past its cap.
	Cut  bool        `json:"cut,omitempty"`
	Tool *Tool       `json:"tool,omitempty"`
	Plan []PlanEntry `json:"plan,omitempty"`
	Ask  *Ask        `json:"ask,omitempty"`
}

// Tool is one tool call.
type Tool struct {
	// Kind is the agent's own label: read, edit, delete, move, search,
	// execute, think, fetch or other.
	Kind   string   `json:"kind"`
	Title  string   `json:"title"`
	Status string   `json:"status"` // pending, in_progress, completed or failed
	Paths  []string `json:"paths,omitempty"`
	// Outside is true when a path lies outside the worktree.
	Outside bool   `json:"outside,omitempty"`
	Diffs   []Diff `json:"diffs,omitempty"`
	Output  string `json:"output,omitempty"`
}

// Diff is an edit the agent reports. The Changes tab, built from git, stays
// the source of truth.
type Diff struct {
	Path string `json:"path"`
	Old  string `json:"old"`
	New  string `json:"new"`
	// NewFile is true when the file did not exist before.
	NewFile bool `json:"newFile,omitempty"`
}

// PlanEntry is one step of the agent's plan.
type PlanEntry struct {
	Text   string `json:"text"`
	Status string `json:"status"` // pending, in_progress or completed
}

// Ask is a permission request.
type Ask struct {
	Title   string   `json:"title"`
	Detail  string   `json:"detail,omitempty"`
	Options []Option `json:"options"`
	// Chosen is the option you picked, "cancelled" if the turn was stopped,
	// or empty while it waits.
	Chosen string `json:"chosen,omitempty"`
	// Auto is true when Tessaly answered for you, because the workspace's
	// permission mode allows the action.
	Auto bool `json:"auto,omitempty"`
}

// Option is one answer to an Ask.
type Option struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Kind is allow_once, allow_always, reject_once or reject_always.
	Kind string `json:"kind"`
}

// ACP wire types, as far as Tessaly reads them.

type contentBlock struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
	URI  string `json:"uri,omitempty"`
	Name string `json:"name,omitempty"`
}

type toolContent struct {
	Type    string        `json:"type"` // content, diff or terminal
	Content *contentBlock `json:"content,omitempty"`
	Path    string        `json:"path,omitempty"`
	OldText *string       `json:"oldText,omitempty"`
	NewText string        `json:"newText,omitempty"`
}

type toolLocation struct {
	Path string `json:"path"`
}

type toolCall struct {
	ToolCallID string          `json:"toolCallId"`
	Title      *string         `json:"title,omitempty"`
	Kind       *string         `json:"kind,omitempty"`
	Status     *string         `json:"status,omitempty"`
	Content    *[]toolContent  `json:"content,omitempty"`
	Locations  *[]toolLocation `json:"locations,omitempty"`
}

type sessionUpdate struct {
	SessionUpdate string          `json:"sessionUpdate"`
	Content       json.RawMessage `json:"content,omitempty"`
	Entries       []struct {
		Content string `json:"content"`
		Status  string `json:"status"`
	} `json:"entries,omitempty"`
	CurrentModeID string `json:"currentModeId,omitempty"`
	Commands      []struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Input       *struct {
			Hint string `json:"hint"`
		} `json:"input"`
	} `json:"availableCommands,omitempty"`
}

// clean makes agent text safe to keep: valid UTF-8, no control characters
// other than newline and tab, and no terminal escape sequences.
func clean(s string) string {
	s = strings.ToValidUTF8(s, "�")
	if !strings.ContainsFunc(s, isControl) {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == 0x1b { // ESC: skip the whole sequence
			i += escLen(s[i:])
			continue
		}
		if r == '\r' && i+1 < len(s) && s[i+1] == '\n' {
			i++
			continue
		}
		if !isControl(r) {
			b.WriteRune(r)
		} else if r == '\r' {
			b.WriteByte('\n')
		}
		i += size
	}
	return b.String()
}

func isControl(r rune) bool {
	return (r < 0x20 && r != '\n' && r != '\t') || r == 0x7f || (r >= 0x80 && r < 0xa0)
}

// escLen returns the length of the escape sequence at the start of s.
func escLen(s string) int {
	if len(s) < 2 {
		return len(s)
	}
	switch s[1] {
	case '[': // CSI: ends with a byte in 0x40..0x7e
		for i := 2; i < len(s); i++ {
			if s[i] >= 0x40 && s[i] <= 0x7e {
				return i + 1
			}
		}
		return len(s)
	case ']', 'P', '_', '^': // OSC and other strings: end with BEL or ESC \
		for i := 2; i < len(s); i++ {
			if s[i] == 0x07 {
				return i + 1
			}
			if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '\\' {
				return i + 2
			}
		}
		return len(s)
	default:
		return 2
	}
}

// capFront keeps the first n bytes of s.
func capFront(s string, n int) (string, bool) {
	if len(s) <= n {
		return s, false
	}
	return strings.ToValidUTF8(s[:n], ""), true
}

// capBack keeps the last n bytes of s.
func capBack(s string, n int) (string, bool) {
	if len(s) <= n {
		return s, false
	}
	return strings.ToValidUTF8(s[len(s)-n:], ""), true
}

// blockText returns the text a content block shows. Resource links show as
// their name or address, and images and audio as a short label.
func blockText(raw json.RawMessage) string {
	var cb contentBlock
	if json.Unmarshal(raw, &cb) != nil {
		return ""
	}
	return cb.text()
}

func (cb contentBlock) text() string {
	switch cb.Type {
	case "text":
		return cb.Text
	case "resource_link":
		if cb.Name != "" {
			return cb.Name
		}
		return cb.URI
	case "image":
		return "[image]"
	case "audio":
		return "[audio]"
	}
	return ""
}

// applyTool merges a tool_call or tool_call_update into t. Fields the
// update leaves out keep their value. dir is the worktree, for spotting
// paths outside it.
func applyTool(t *Tool, u toolCall, dir string) {
	if u.Title != nil {
		t.Title, _ = capFront(clean(*u.Title), maxTitle)
	}
	if u.Kind != nil {
		t.Kind, _ = capFront(clean(*u.Kind), 20)
	}
	if u.Status != nil {
		t.Status, _ = capFront(clean(*u.Status), 20)
	}
	if u.Locations != nil {
		t.Paths = t.Paths[:0]
		for _, l := range *u.Locations {
			if len(t.Paths) == maxPaths {
				break
			}
			t.Paths = append(t.Paths, cleanPath(l.Path, dir))
		}
	}
	if u.Content != nil {
		t.Diffs, t.Output = nil, ""
		var out strings.Builder
		for _, c := range *u.Content {
			switch c.Type {
			case "content":
				if c.Content != nil {
					out.WriteString(c.Content.text())
				}
			case "diff":
				if len(t.Diffs) == maxDiffs {
					continue
				}
				d := Diff{Path: cleanPath(c.Path, dir), NewFile: c.OldText == nil}
				if c.OldText != nil {
					d.Old, _ = capFront(clean(*c.OldText), MaxDiff)
				}
				d.New, _ = capFront(clean(c.NewText), MaxDiff)
				t.Diffs = append(t.Diffs, d)
			}
		}
		t.Output, _ = capBack(clean(out.String()), MaxOutput)
	}
	t.Outside = false
	for _, p := range t.Paths {
		t.Outside = t.Outside || outside(p)
	}
	for _, d := range t.Diffs {
		t.Outside = t.Outside || outside(d.Path)
	}
}

// cleanPath shows path relative to the worktree dir when it lies inside it.
func cleanPath(path, dir string) string {
	path, _ = capFront(clean(path), 4096)
	if dir == "" || !filepath.IsAbs(path) {
		return path
	}
	rel, err := filepath.Rel(dir, filepath.Clean(path))
	if err != nil || rel == ".." || strings.HasPrefix(rel, "../") {
		return path
	}
	return rel
}

// outside reports whether a cleaned path points outside the worktree.
func outside(p string) bool {
	return filepath.IsAbs(p) || p == ".." || strings.HasPrefix(p, "../")
}
