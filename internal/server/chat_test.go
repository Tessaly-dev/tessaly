// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"encoding/json"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/tessaly-dev/tessaly/internal/chat"
	"github.com/tessaly-dev/tessaly/internal/config"
)

// fakeACP builds the scripted ACP agent once per test.
func fakeACP(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "fakeacp")
	if out, err := exec.Command("go", "build", "-o", bin, "../chat/fakeacp").CombinedOutput(); err != nil {
		t.Fatalf("build fakeacp: %v: %s", err, out)
	}
	return bin
}

// chatMsg is one message on the chat socket.
type chatMsg struct {
	Type  string     `json:"type"`
	Item  *chat.Item `json:"item"`
	ID    string     `json:"id"`
	Text  string     `json:"text"`
	State *chat.State
}

// readChat reads chat messages until done returns true for one.
func readChat(ctx context.Context, t *testing.T, conn *websocket.Conn, done func(chatMsg) bool) []chatMsg {
	t.Helper()
	var got []chatMsg
	for {
		typ, b, err := conn.Read(ctx)
		if err != nil {
			t.Fatalf("read: %v (after %d messages)", err, len(got))
		}
		if typ != websocket.MessageText {
			t.Fatalf("message type = %v, want text", typ)
		}
		var m chatMsg
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		got = append(got, m)
		if done(m) {
			return got
		}
	}
}

func TestChatFlow(t *testing.T) {
	agent := fakeACP(t)
	srv, h := startServer(t, map[string]config.Agent{"fake": {Command: []string{agent}, Chat: true}})
	c := signIn(t, h)
	ws := newWorkspace(t, h, c, "chatty")

	if rec := send(t, h, http.MethodPost, wsPath(ws, "chat/messages"), `{"text":"hi"}`, c, nil); rec.Code != http.StatusConflict {
		t.Errorf("send with no agent = %d, want 409", rec.Code)
	}
	if rec := send(t, h, http.MethodPost, wsPath(ws, "start"), startBody("fake", "please ask first"), c, nil); rec.Code != http.StatusOK {
		t.Fatalf("start = %d: %s", rec.Code, rec.Body)
	}
	t.Cleanup(func() { send(t, h, http.MethodPost, wsPath(ws, "stop"), "", c, nil) })

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, _, err := dialAt(ctx, srv, wsPath(ws, "chat"), c, sameOrigin)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = conn.CloseNow() }()

	var ask *chat.Item
	readChat(ctx, t, conn, func(m chatMsg) bool {
		if m.Item != nil && m.Item.Kind == chat.KindAsk {
			ask = m.Item
		}
		return ask != nil
	})

	// The list shows exactly why the workspace needs you.
	var list []workspaceView
	_ = json.NewDecoder(send(t, h, http.MethodGet, "/api/v1/workspaces", "", c, nil).Body).Decode(&list)
	if len(list) != 1 || !list[0].Approval || !list[0].Waiting || !list[0].Chat {
		t.Fatalf("list = %+v, want approval and waiting on a chat", list)
	}

	// Always allow goes through its own route, which can ask for a fresh
	// passkey check. The plain route refuses it.
	body := func(option string) string {
		b, _ := json.Marshal(map[string]string{"ask": ask.ID, "option": option})
		return string(b)
	}
	if rec := send(t, h, http.MethodPost, wsPath(ws, "chat/answer"), body("always"), c, nil); rec.Code != http.StatusForbidden {
		t.Errorf("always allow on the plain route = %d, want 403", rec.Code)
	}
	if rec := send(t, h, http.MethodPost, wsPath(ws, "chat/answer"), body("yes"), c, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("answer = %d: %s", rec.Code, rec.Body)
	}
	readChat(ctx, t, conn, func(m chatMsg) bool { return m.State != nil && !m.State.Working })

	// A follow-up message, then a mode change.
	if rec := send(t, h, http.MethodPost, wsPath(ws, "chat/messages"), `{"text":"edit please"}`, c, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("send = %d: %s", rec.Code, rec.Body)
	}
	readChat(ctx, t, conn, func(m chatMsg) bool {
		return m.Item != nil && m.Item.Kind == chat.KindTool && len(m.Item.Tool.Diffs) == 1
	})
	readChat(ctx, t, conn, func(m chatMsg) bool { return m.State != nil && !m.State.Working })
	if rec := send(t, h, http.MethodPost, wsPath(ws, "chat/mode"), `{"id":"nope"}`, c, nil); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown mode = %d, want 400", rec.Code)
	}
	if rec := send(t, h, http.MethodPost, wsPath(ws, "chat/mode"), `{"id":"auto"}`, c, nil); rec.Code != http.StatusNoContent {
		t.Errorf("mode = %d: %s", rec.Code, rec.Body)
	}
	if rec := send(t, h, http.MethodPost, wsPath(ws, "chat/messages"), `{"text":""}`, c, nil); rec.Code != http.StatusBadRequest {
		t.Errorf("empty message = %d, want 400", rec.Code)
	}

	// After the agent stops, the socket sends the saved chat and closes.
	if rec := send(t, h, http.MethodPost, wsPath(ws, "stop"), "", c, nil); rec.Code != http.StatusOK {
		t.Fatalf("stop = %d", rec.Code)
	}
	conn2, _, err := dialAt(ctx, srv, wsPath(ws, "chat"), c, sameOrigin)
	if err != nil {
		t.Fatalf("dial after stop: %v", err)
	}
	defer func() { _ = conn2.CloseNow() }()
	var texts []string
	for {
		_, b, err := conn2.Read(ctx)
		if err != nil {
			if websocket.CloseStatus(err) != websocket.StatusNormalClosure {
				t.Fatalf("close = %v, want normal closure", err)
			}
			break
		}
		var m chatMsg
		_ = json.Unmarshal(b, &m)
		if m.Item != nil {
			texts = append(texts, m.Item.Text)
		}
	}
	all := strings.Join(texts, "|")
	if !strings.Contains(all, "please ask first") || !strings.Contains(all, "edit please") || !strings.Contains(all, "I fixed the **cookie**.") {
		t.Errorf("history = %q", all)
	}
}

func TestChatSocketRejectsOtherOrigins(t *testing.T) {
	srv, h := startServer(t, nil)
	c := signIn(t, h)
	ws := newWorkspace(t, h, c, "origin")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, code, err := dialAt(ctx, srv, wsPath(ws, "chat"), c, "https://evil.example"); err == nil || code != http.StatusForbidden {
		t.Errorf("other origin: code %d, err %v; want 403", code, err)
	}
	if _, code, err := dialAt(ctx, srv, wsPath(ws, "chat"), nil, sameOrigin); err == nil || code != http.StatusUnauthorized {
		t.Errorf("signed out: code %d, err %v; want 401", code, err)
	}
}

func TestChatAgentRejectsPromptPlaceholder(t *testing.T) {
	_, h := startServer(t, nil)
	c := signIn(t, h)
	body := `{"name":"bad","command":["sh","{prompt}"],"chat":true}`
	if rec := send(t, h, http.MethodPost, "/api/v1/agents", body, c, nil); rec.Code != http.StatusBadRequest {
		t.Errorf("chat agent with {prompt} = %d, want 400", rec.Code)
	}
	body = `{"name":"good","command":["sh"],"chat":true}`
	rec := send(t, h, http.MethodPost, "/api/v1/agents", body, c, nil)
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"chat":true`) {
		t.Errorf("chat agent = %d: %s", rec.Code, rec.Body)
	}
}
