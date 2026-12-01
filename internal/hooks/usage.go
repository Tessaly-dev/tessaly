// SPDX-License-Identifier: Apache-2.0

package hooks

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

// maxTranscript is how much of the end of a transcript TurnUsage reads.
const maxTranscript = 64 << 20

// maxTokens caps each token count the daemon accepts from a hook.
const maxTokens = 1 << 40

// Usage is the token usage of one agent turn, as the agent's own
// transcript records it.
type Usage struct {
	Model      string `json:"model"`
	Input      int64  `json:"input"`
	Output     int64  `json:"output"`
	CacheRead  int64  `json:"cache_read"`
	CacheWrite int64  `json:"cache_write"`
}

// Total is every token the turn used.
func (u Usage) Total() int64 { return u.Input + u.Output + u.CacheRead + u.CacheWrite }

// valid reports whether u looks like real token counts. It comes from the
// agent, so the daemon checks it before it logs it.
func (u Usage) valid() bool {
	for _, n := range []int64{u.Input, u.Output, u.CacheRead, u.CacheWrite} {
		if n < 0 || n > maxTokens {
			return false
		}
	}
	if len(u.Model) > 100 {
		return false
	}
	for _, c := range u.Model {
		if !modelRune(c) {
			return false
		}
	}
	return true
}

// modelRune reports whether c may appear in a model name.
func modelRune(c rune) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("-._[]:/@", c)
}

// data returns u as activity event data.
func (u Usage) data(into map[string]string) {
	if u.Model != "" {
		into["model"] = u.Model
	}
	into["input_tokens"] = strconv.FormatInt(u.Input, 10)
	into["output_tokens"] = strconv.FormatInt(u.Output, 10)
	into["cache_read_tokens"] = strconv.FormatInt(u.CacheRead, 10)
	into["cache_write_tokens"] = strconv.FormatInt(u.CacheWrite, 10)
}

// shortCount writes n as 950, 12.3k or 1.2M.
func shortCount(n int64) string {
	switch {
	case n >= 1_000_000:
		return strconv.FormatFloat(float64(n)/1_000_000, 'f', 1, 64) + "M"
	case n >= 1_000:
		return strconv.FormatFloat(float64(n)/1_000, 'f', 1, 64) + "k"
	}
	return strconv.FormatInt(n, 10)
}

// dollars writes an estimate in US dollars, such as "about $0.42" or
// "under $0.01".
func dollars(usd float64) string {
	if usd < 0.005 {
		return "under $0.01"
	}
	return "about $" + strconv.FormatFloat(usd, 'f', 2, 64)
}

// transcriptLine holds the fields TurnUsage reads from a Claude Code
// transcript line.
type transcriptLine struct {
	Type    string `json:"type"`
	Message struct {
		ID      string          `json:"id"`
		Model   string          `json:"model"`
		Content json.RawMessage `json:"content"`
		Usage   *struct {
			Input      int64 `json:"input_tokens"`
			Output     int64 `json:"output_tokens"`
			CacheRead  int64 `json:"cache_read_input_tokens"`
			CacheWrite int64 `json:"cache_creation_input_tokens"`
		} `json:"usage"`
	} `json:"message"`
}

// prompt reports whether l is a prompt from the person, which starts a
// turn, rather than a tool result sent back to the model.
func (l transcriptLine) prompt() bool {
	if l.Type != "user" {
		return false
	}
	var blocks []struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(l.Message.Content, &blocks) != nil {
		return true // A plain string is a typed prompt.
	}
	for _, b := range blocks {
		if b.Type == "tool_result" {
			return false
		}
	}
	return true
}

// TurnUsage adds up the tokens of the last turn in a Claude Code
// transcript: every model reply since the person's last prompt. Claude Code
// writes a reply over several lines that repeat its usage, so each reply
// counts once.
func TurnUsage(path string) (Usage, error) {
	if !strings.HasSuffix(path, ".jsonl") {
		return Usage{}, errors.New("transcript is not a .jsonl file")
	}
	f, err := os.Open(path) // #nosec G304 -- the agent's own transcript, read as the agent's own user.
	if err != nil {
		return Usage{}, err
	}
	defer func() { _ = f.Close() }()
	st, err := f.Stat()
	if err != nil {
		return Usage{}, err
	}
	if !st.Mode().IsRegular() {
		return Usage{}, errors.New("transcript is not a regular file")
	}
	r := bufio.NewReader(f)
	if st.Size() > maxTranscript {
		if _, err := f.Seek(st.Size()-maxTranscript, io.SeekStart); err != nil {
			return Usage{}, err
		}
		r.Reset(f)
		_, _ = r.ReadBytes('\n') // Skip the cut line.
	}

	type reply struct {
		model                             string
		input, output, cacheRead, cacheWr int64
	}
	var order []string
	replies := map[string]reply{}
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			var l transcriptLine
			if json.Unmarshal(line, &l) == nil {
				switch {
				case l.prompt():
					order, replies = nil, map[string]reply{}
				case l.Type == "assistant" && l.Message.Usage != nil:
					id := l.Message.ID
					if id == "" {
						id = fmt.Sprint(len(order))
					}
					if _, seen := replies[id]; !seen {
						order = append(order, id)
					}
					u := l.Message.Usage
					replies[id] = reply{l.Message.Model, u.Input, u.Output, u.CacheRead, u.CacheWrite}
				}
			}
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return Usage{}, err
		}
	}
	var u Usage
	for _, id := range order {
		rp := replies[id]
		if rp.model != "" && rp.model != "<synthetic>" {
			u.Model = rp.model
		}
		u.Input += rp.input
		u.Output += rp.output
		u.CacheRead += rp.cacheRead
		u.CacheWrite += rp.cacheWr
	}
	return u, nil
}
