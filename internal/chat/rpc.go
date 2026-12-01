// SPDX-License-Identifier: Apache-2.0

package chat

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
)

// MaxLine caps one JSON-RPC message from the agent. A longer line is
// dropped, so a runaway agent cannot make the daemon hold unbounded memory.
const MaxLine = 1 << 20

// JSON-RPC error codes Tessaly sends or reads.
const (
	codeMethodNotFound = -32601
	codeAuthRequired   = -32000
)

// rpcError is an error reply from the agent.
type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *rpcError) Error() string { return fmt.Sprintf("%s (code %d)", e.Message, e.Code) }

// message is any JSON-RPC 2.0 message. Requests have a method and an id,
// notifications a method only, and replies an id with a result or an error.
type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// conn speaks newline-delimited JSON-RPC 2.0 over the agent's stdin and
// stdout. Tessaly is the client: it calls the agent, and handles the few
// requests the agent sends back.
type conn struct {
	w io.Writer

	wmu sync.Mutex // orders writes

	mu      sync.Mutex
	nextID  int64
	pending map[int64]chan message
	closed  bool
}

func newConn(w io.Writer) *conn {
	return &conn{w: w, pending: make(map[int64]chan message)}
}

// errClosed means the agent's output ended, usually because it exited.
var errClosed = errors.New("the agent closed the connection")

// call sends a request and waits for its reply.
func (c *conn) call(ctx context.Context, method string, params, result any) error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return errClosed
	}
	c.nextID++
	id := c.nextID
	ch := make(chan message, 1)
	c.pending[id] = ch
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
	}()

	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	idRaw, _ := json.Marshal(id)
	if err := c.send(message{ID: idRaw, Method: method, Params: raw}); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case m, ok := <-ch:
		if !ok {
			return errClosed
		}
		if m.Error != nil {
			return m.Error
		}
		if result == nil || len(m.Result) == 0 {
			return nil
		}
		return json.Unmarshal(m.Result, result)
	}
}

// notify sends a notification, which gets no reply.
func (c *conn) notify(method string, params any) error {
	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	return c.send(message{Method: method, Params: raw})
}

// reply answers a request from the agent.
func (c *conn) reply(id json.RawMessage, result any, rerr *rpcError) error {
	m := message{ID: id, Error: rerr}
	if rerr == nil {
		raw, err := json.Marshal(result)
		if err != nil {
			return err
		}
		m.Result = raw
	}
	return c.send(m)
}

func (c *conn) send(m message) error {
	m.JSONRPC = "2.0"
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	c.wmu.Lock()
	defer c.wmu.Unlock()
	_, err = c.w.Write(append(b, '\n'))
	return err
}

// read reads messages from r until it ends. Replies go to the waiting call.
// Requests and notifications go to handle, one at a time, in order.
func (c *conn) read(r io.Reader, handle func(message)) {
	defer c.close()
	br := bufio.NewReaderSize(r, 64<<10)
	for {
		line, err := readLine(br)
		if len(line) > 0 {
			c.dispatch(line, handle)
		}
		if err != nil {
			return
		}
	}
}

// readLine returns the next line without its newline. A line over MaxLine
// is skipped and returned empty.
func readLine(br *bufio.Reader) ([]byte, error) {
	var buf []byte
	tooLong := false
	for {
		part, err := br.ReadSlice('\n')
		if !tooLong {
			if len(buf)+len(part) > MaxLine {
				tooLong, buf = true, nil
			} else {
				buf = append(buf, part...)
			}
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if tooLong {
			return nil, err
		}
		return bytes.TrimSpace(buf), err
	}
}

func (c *conn) dispatch(line []byte, handle func(message)) {
	var m message
	if json.Unmarshal(line, &m) != nil {
		return // Agents may print other lines. Ignore what is not JSON-RPC.
	}
	if m.Method == "" {
		var id int64
		if json.Unmarshal(m.ID, &id) != nil {
			return
		}
		c.mu.Lock()
		ch := c.pending[id]
		c.mu.Unlock()
		if ch != nil {
			select {
			case ch <- m:
			default:
			}
		}
		return
	}
	handle(m)
}

// close fails every waiting call.
func (c *conn) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	c.closed = true
	for id, ch := range c.pending {
		close(ch)
		delete(c.pending, id)
	}
}
