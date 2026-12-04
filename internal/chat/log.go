// SPDX-License-Identifier: Apache-2.0

package chat

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// DefaultMaxLog caps a chat log file. A run that starts with a full log moves
// it to <path>.1, and a run that fills it stops saving.
const DefaultMaxLog = 16 << 20

// logLine is one line of a chat log: an item, or the agent's session id.
// A later line for the same item id replaces the earlier one.
type logLine struct {
	Item      *Item  `json:"item,omitempty"`
	SessionID string `json:"sessionId,omitempty"`
}

// logFile appends JSON lines to a chat log, up to max bytes.
type logFile struct {
	f    *os.File
	size int64
	max  int64
}

// openLog opens the chat log at path for appending, mode 0600 in a 0700
// folder. An empty path gives a log that saves nothing.
func openLog(path string, maxSize int64) (*logFile, error) {
	if path == "" {
		return &logFile{}, nil
	}
	if maxSize <= 0 {
		maxSize = DefaultMaxLog
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create chat log folder: %w", err)
	}
	if info, err := os.Lstat(path); err == nil && info.Size() >= maxSize {
		if err := os.Rename(path, path+".1"); err != nil {
			return nil, fmt.Errorf("rotate chat log: %w", err)
		}
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND|syscall.O_NOFOLLOW, 0o600) // #nosec G304 -- the caller builds path from the workspace id.
	if err != nil {
		return nil, fmt.Errorf("open chat log: %w", err)
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("open chat log: %w", err)
	}
	return &logFile{f: f, size: info.Size(), max: maxSize}, nil
}

func (l *logFile) writeItem(it *Item)     { l.write(logLine{Item: it}) }
func (l *logFile) writeSession(id string) { l.write(logLine{SessionID: id}) }

func (l *logFile) write(line logLine) {
	if l.f == nil {
		return
	}
	b, err := json.Marshal(line)
	if err != nil || l.size+int64(len(b))+1 > l.max {
		return
	}
	n, _ := l.f.Write(append(b, '\n'))
	l.size += int64(n)
}

func (l *logFile) close() error {
	if l.f == nil {
		return nil
	}
	err := l.f.Close()
	l.f = nil
	return err
}

// ReadLog returns the items in the chat log at path, oldest first, at most
// the last maxMemory of them, and the agent's last session id.
func ReadLog(path string) ([]Item, string, error) {
	if path == "" {
		return nil, "", nil
	}
	f, err := os.Open(path) // #nosec G304 -- the caller builds path from the workspace id.
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = f.Close() }()

	var items []Item
	index := make(map[string]int)
	sessionID := ""
	br := bufio.NewReaderSize(f, 64<<10)
	for {
		raw, err := readLine(br)
		if len(raw) > 0 {
			var line logLine
			if json.Unmarshal(raw, &line) == nil {
				switch {
				case line.SessionID != "":
					sessionID = line.SessionID
				case line.Item != nil && line.Item.ID != "":
					if i, ok := index[line.Item.ID]; ok {
						items[i] = *line.Item
					} else {
						index[line.Item.ID] = len(items)
						items = append(items, *line.Item)
					}
				}
			}
		}
		if err != nil {
			break
		}
	}
	if len(items) > maxMemory {
		items = items[len(items)-maxMemory:]
	}
	return items, sessionID, nil
}

// History returns what a subscriber gets for an agent that is not running:
// the chat log as updates.
func History(path string) ([][]byte, error) {
	items, _, err := ReadLog(path)
	if err != nil {
		return nil, err
	}
	ptrs := make([]*Item, len(items))
	for i := range items {
		ptrs[i] = &items[i]
	}
	return Snapshot(State{}, ptrs), nil
}
