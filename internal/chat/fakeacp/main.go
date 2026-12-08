// SPDX-License-Identifier: Apache-2.0

// Command fakeacp is a scripted ACP agent for tests. It needs no model and no
// keys. What it does depends on words in your message:
//
//	ask    asks permission to run a command, then runs it if allowed
//	write  asks permission to edit a file, then edits it if allowed
//	edit   reports an edit with a diff
//	fs     tries to read a file through Tessaly, which must refuse
//	slow   streams slowly until the turn is stopped
//	crash  exits with code 3
//
// Any other message gets a thought and an echo.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type msg struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

var (
	outMu     sync.Mutex
	waitMu    sync.Mutex
	waiting   = map[string]chan msg{}
	nextID    atomic.Int64
	cancelled atomic.Bool
	cwd       string
)

func write(m any) {
	b, _ := json.Marshal(m)
	outMu.Lock()
	defer outMu.Unlock()
	_, _ = os.Stdout.Write(append(b, '\n'))
}

func reply(id json.RawMessage, result any) {
	write(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}

func update(u map[string]any) {
	write(map[string]any{"jsonrpc": "2.0", "method": "session/update",
		"params": map[string]any{"sessionId": "fake-1", "update": u}})
}

func say(kind, text string) {
	update(map[string]any{"sessionUpdate": kind, "content": map[string]string{"type": "text", "text": text}})
}

// call sends a request to the client and waits for the reply.
func call(method string, params any) msg {
	id := fmt.Sprint(nextID.Add(1))
	ch := make(chan msg, 1)
	waitMu.Lock()
	waiting[id] = ch
	waitMu.Unlock()
	write(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	return <-ch
}

func main() {
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 1<<20), 1<<20)
	for in.Scan() {
		var m msg
		if json.Unmarshal(in.Bytes(), &m) != nil {
			continue
		}
		if m.Method == "" {
			var id string
			_ = json.Unmarshal(m.ID, &id)
			waitMu.Lock()
			ch := waiting[id]
			delete(waiting, id)
			waitMu.Unlock()
			if ch != nil {
				ch <- m
			}
			continue
		}
		go handle(m)
	}
}

func handle(m msg) {
	switch m.Method {
	case "initialize":
		reply(m.ID, map[string]any{"protocolVersion": 1, "agentCapabilities": map[string]any{"loadSession": true}})
	case "session/new", "session/load":
		var p struct {
			Cwd string `json:"cwd"`
		}
		_ = json.Unmarshal(m.Params, &p)
		cwd = p.Cwd
		if m.Method == "session/load" {
			say("agent_message_chunk", "replayed history that Tessaly must not show twice")
		}
		reply(m.ID, map[string]any{
			"sessionId": "fake-1",
			"modes": map[string]any{"currentModeId": "ask", "availableModes": []map[string]string{
				{"id": "ask", "name": "Ask before changes"}, {"id": "auto", "name": "Edit files freely"}}},
			"models": map[string]any{"currentModelId": "small", "availableModels": []map[string]string{
				{"modelId": "small", "name": "Small model"}, {"modelId": "large", "name": "Large model"}}},
		})
		update(map[string]any{"sessionUpdate": "available_commands_update", "availableCommands": []map[string]any{
			{"name": "review", "description": "Review the changes on this branch"},
			{"name": "test", "description": "Run the tests", "input": map[string]string{"hint": "test name or path"}},
			{"name": "bad name", "description": "dropped: has a space"}}})
	case "session/set_mode":
		var p struct {
			ModeID string `json:"modeId"`
		}
		_ = json.Unmarshal(m.Params, &p)
		update(map[string]any{"sessionUpdate": "current_mode_update", "currentModeId": p.ModeID})
		reply(m.ID, map[string]any{})
	case "session/set_model":
		reply(m.ID, map[string]any{})
	case "session/cancel":
		cancelled.Store(true)
	case "session/prompt":
		var p struct {
			Prompt []struct {
				Text string `json:"text"`
			} `json:"prompt"`
		}
		_ = json.Unmarshal(m.Params, &p)
		text := ""
		for _, b := range p.Prompt {
			text += b.Text
		}
		cancelled.Store(false)
		reply(m.ID, map[string]string{"stopReason": prompt(text)})
	default:
		if len(m.ID) > 0 {
			write(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32601, "message": "no"}})
		}
	}
}

// askFor reports a pending tool call, asks permission for it, and returns
// the option picked, or "cancelled".
func askFor(id, title, kind string) string {
	update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": id, "title": title, "kind": kind, "status": "pending"})
	r := call("session/request_permission", map[string]any{
		"sessionId": "fake-1",
		"toolCall":  map[string]any{"toolCallId": id, "title": title, "kind": kind},
		"options": []map[string]string{
			{"optionId": "yes", "name": "Allow once", "kind": "allow_once"},
			{"optionId": "always", "name": "Always allow", "kind": "allow_always"},
			{"optionId": "no", "name": "Reject", "kind": "reject_once"}},
	})
	var res struct {
		Outcome struct {
			Outcome  string `json:"outcome"`
			OptionID string `json:"optionId"`
		} `json:"outcome"`
	}
	_ = json.Unmarshal(r.Result, &res)
	if res.Outcome.Outcome == "cancelled" {
		return "cancelled"
	}
	return res.Outcome.OptionID
}

func prompt(text string) string {
	switch {
	case strings.Contains(text, "crash"):
		fmt.Fprintln(os.Stderr, "fakeacp: crashing as asked")
		os.Exit(3)
	case strings.Contains(text, "write"):
		switch askFor("write-1", "Write notes.md", "edit") {
		case "cancelled":
			return "cancelled"
		case "no":
			say("agent_message_chunk", "OK, I did not write it.")
			return "end_turn"
		}
		update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "write-1", "status": "completed"})
		say("agent_message_chunk", "I wrote the notes.")
	case strings.Contains(text, "ask"):
		update(map[string]any{"sessionUpdate": "plan", "entries": []map[string]string{
			{"content": "Run the tests", "status": "in_progress", "priority": "high"}}})
		answer := askFor("run-1", "npm test", "execute")
		if answer == "cancelled" {
			return "cancelled"
		}
		if answer == "no" {
			update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "run-1", "status": "failed"})
			say("agent_message_chunk", "OK, I did not run it.")
			return "end_turn"
		}
		update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "run-1", "status": "completed",
			"content": []map[string]any{{"type": "content", "content": map[string]string{"type": "text", "text": "\x1b[32mPASS\x1b[0m 12 tests"}}}})
		update(map[string]any{"sessionUpdate": "plan", "entries": []map[string]string{
			{"content": "Run the tests", "status": "completed", "priority": "high"}}})
		say("agent_message_chunk", "All 12 tests pass.")
	case strings.Contains(text, "edit"):
		update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "edit-1", "title": "Edit login.ts", "kind": "edit", "status": "completed",
			"locations": []map[string]string{{"path": filepath.Join(cwd, "src", "login.ts")}},
			"content": []map[string]any{{"type": "diff", "path": filepath.Join(cwd, "src", "login.ts"),
				"oldText": "res.cookie(sid)\n", "newText": "res.clearCookie(sid)\n"}}})
		say("agent_message_chunk", "I fixed the **cookie**.")
	case strings.Contains(text, "fs"):
		r := call("fs/read_text_file", map[string]string{"sessionId": "fake-1", "path": "/etc/hostname"})
		if r.Error != nil && r.Error.Code == -32601 {
			say("agent_message_chunk", "Tessaly refused to read files for me.")
		} else {
			say("agent_message_chunk", "Tessaly read a file for me.")
		}
	case strings.Contains(text, "slow"):
		for i := 0; i < 600; i++ {
			if cancelled.Load() {
				return "cancelled"
			}
			say("agent_message_chunk", ".")
			time.Sleep(50 * time.Millisecond)
		}
	default:
		say("agent_thought_chunk", "Thinking about it.")
		say("agent_message_chunk", "You said: ")
		say("agent_message_chunk", text)
	}
	return "end_turn"
}
