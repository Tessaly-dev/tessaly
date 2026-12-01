// SPDX-License-Identifier: Apache-2.0

package server

import (
	"context"
	"errors"
	"net/http"
	"os"

	"github.com/coder/websocket"

	"github.com/tessaly-dev/tessaly/internal/auth"
	"github.com/tessaly-dev/tessaly/internal/chat"
	"github.com/tessaly-dev/tessaly/internal/store"
)

// chatHandlers serve the chat of a workspace whose agent speaks ACP.
type chatHandlers struct {
	ws workspaceHandlers
}

// stream sends a workspace's chat over a WebSocket as JSON text messages:
// first the state and every item so far, then updates as they come. When no
// chat agent runs, it sends the saved chat and closes.
func (h chatHandlers) stream(w http.ResponseWriter, r *http.Request) {
	ws, ok := h.ws.find(w, r)
	if !ok {
		return
	}
	// Accept checks that Origin matches Host. See terminal for the rest.
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{auth.Protocol}})
	if err != nil {
		return
	}
	defer func() { _ = conn.CloseNow() }()
	// The browser sends nothing. CloseRead notices when it goes away.
	ctx := conn.CloseRead(r.Context())

	s := h.ws.manager.Chat(ws.ID)
	if s == nil {
		history, err := chat.History(h.ws.manager.ChatLogPath(ws.ID))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			_ = conn.Close(websocket.StatusInternalError, "cannot read the chat")
			return
		}
		if err != nil {
			history = chat.Snapshot(chat.State{}, nil)
		}
		if sendAll(ctx, conn, history) == nil {
			_ = conn.Close(websocket.StatusNormalClosure, "not running")
		}
		return
	}

	snapshot, updates, cancel := s.Subscribe()
	defer cancel()
	if sendAll(ctx, conn, snapshot) != nil {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case b, ok := <-updates:
			if !ok {
				// The agent exited, or this browser fell behind. Either way
				// the browser reconnects for a fresh snapshot.
				_ = conn.Close(websocket.StatusNormalClosure, "stream ended")
				return
			}
			if sendText(ctx, conn, b) != nil {
				return
			}
		}
	}
}

func sendAll(ctx context.Context, conn *websocket.Conn, msgs [][]byte) error {
	for _, b := range msgs {
		if err := sendText(ctx, conn, b); err != nil {
			return err
		}
	}
	return nil
}

func sendText(ctx context.Context, conn *websocket.Conn, b []byte) error {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	return conn.Write(ctx, websocket.MessageText, b)
}

// session returns the running chat of the workspace in the request, or
// replies 409.
func (h chatHandlers) session(w http.ResponseWriter, r *http.Request) (*chat.Session, store.Workspace, bool) {
	ws, ok := h.ws.find(w, r)
	if !ok {
		return nil, ws, false
	}
	s := h.ws.manager.Chat(ws.ID)
	if s == nil {
		writeError(w, http.StatusConflict, "no chat agent is running in this workspace")
		return nil, ws, false
	}
	return s, ws, true
}

// send sends your message to the agent.
func (h chatHandlers) send(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Text string `json:"text"`
	}
	s, _, ok := h.session(w, r)
	// JSON escapes can make the body several times longer than the text.
	if !ok || !readJSONMax(w, r, &body, 4*chat.MaxMessage) {
		return
	}
	chatReply(w, s.Send(body.Text))
}

// answer answers a permission request. "Always allow" answers go to
// answerAlways, which needs a fresh passkey check once a passkey exists.
func (h chatHandlers) answer(fresh bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Ask    string `json:"ask"`
			Option string `json:"option"`
		}
		s, _, ok := h.session(w, r)
		if !ok || !readJSON(w, r, &body) {
			return
		}
		chatReply(w, s.Answer(body.Ask, body.Option, fresh))
	}
}

func (h chatHandlers) cancel(w http.ResponseWriter, r *http.Request) {
	s, _, ok := h.session(w, r)
	if ok {
		chatReply(w, s.Cancel())
	}
}

// choose switches the agent's mode or model to one it offers.
func (h chatHandlers) choose(set func(*chat.Session, string) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ID string `json:"id"`
		}
		s, _, ok := h.session(w, r)
		if !ok || !readJSON(w, r, &body) {
			return
		}
		chatReply(w, set(s, body.ID))
	}
}

func chatReply(w http.ResponseWriter, err error) {
	switch {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, chat.ErrBadMessage), errors.Is(err, chat.ErrNoSuchItem):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, chat.ErrNeedsFresh):
		writeError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, chat.ErrBusy), errors.Is(err, chat.ErrNotReady), errors.Is(err, chat.ErrNoSuchAsk):
		writeError(w, http.StatusConflict, err.Error())
	default:
		// The agent's own error, cleaned and capped by the chat package.
		writeError(w, http.StatusBadGateway, err.Error())
	}
}
