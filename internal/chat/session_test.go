// SPDX-License-Identifier: Apache-2.0

package chat

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

var fakeAgent string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "fakeacp")
	if err != nil {
		panic(err)
	}
	fakeAgent = filepath.Join(dir, "fakeacp")
	if out, err := exec.Command("go", "build", "-o", fakeAgent, "./fakeacp").CombinedOutput(); err != nil {
		panic(string(out))
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// watcher collects updates and notes from a session.
type watcher struct {
	mu    sync.Mutex
	items map[string]Item
	order []string
	state State
	notes []Note
}

func (w *watcher) note(n Note) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.notes = append(w.notes, n)
}

func (w *watcher) take(b []byte) {
	var u update
	if json.Unmarshal(b, &u) != nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	switch u.Type {
	case "state":
		w.state = *u.State
	case "item":
		if _, ok := w.items[u.Item.ID]; !ok {
			w.order = append(w.order, u.Item.ID)
		}
		w.items[u.Item.ID] = *u.Item
	case "append":
		it := w.items[u.ID]
		it.Text += u.Text
		w.items[u.ID] = it
	}
}

func (w *watcher) list() []Item {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := make([]Item, len(w.order))
	for i, id := range w.order {
		out[i] = w.items[id]
	}
	return out
}

func start(t *testing.T, prompt, log string) (*Session, *watcher) {
	t.Helper()
	return startMode(t, prompt, log, "")
}

func startMode(t *testing.T, prompt, log, mode string) (*Session, *watcher) {
	t.Helper()
	w := &watcher{items: map[string]Item{}}
	dir := t.TempDir()
	s, err := Start(Options{Argv: []string{fakeAgent}, Dir: dir, Env: os.Environ(), Log: log, Prompt: prompt, Mode: mode, Notify: w.note})
	if err != nil {
		t.Fatal(err)
	}
	snap, ch, cancel := s.Subscribe()
	for _, b := range snap {
		w.take(b)
	}
	go func() {
		for b := range ch {
			w.take(b)
		}
	}()
	t.Cleanup(func() {
		cancel()
		s.Stop(context.Background(), time.Second)
	})
	return s, w
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func find(items []Item, kind string) *Item {
	for i := range items {
		if items[i].Kind == kind {
			return &items[i]
		}
	}
	return nil
}

func TestEchoTurn(t *testing.T) {
	s, w := start(t, "hello there", "")
	eventually(t, "the turn to end", func() bool { return s.Waiting() && find(w.list(), KindAgent) != nil })
	items := w.list()
	if u := find(items, KindUser); u == nil || u.Text != "hello there" {
		t.Fatalf("user item = %+v", u)
	}
	if th := find(items, KindThought); th == nil || th.Text != "Thinking about it." {
		t.Fatalf("thought = %+v", th)
	}
	if a := find(items, KindAgent); a.Text != "You said: hello there" {
		t.Fatalf("agent text = %q, want the two chunks joined", a.Text)
	}
	w.mu.Lock()
	st := w.state
	w.mu.Unlock()
	if !st.Ready || st.Working || st.Mode != "ask" || len(st.Modes) != 2 || st.Model != "small" || len(st.Models) != 2 {
		t.Fatalf("state = %+v", st)
	}
}

func TestCommandsFromAgent(t *testing.T) {
	_, w := start(t, "hello", "")
	var st State
	eventually(t, "the commands", func() bool {
		w.mu.Lock()
		defer w.mu.Unlock()
		st = w.state
		return len(st.Commands) > 0
	})
	want := []Command{
		{Name: "review", Description: "Review the changes on this branch"},
		{Name: "test", Description: "Run the tests", Hint: "test name or path"},
	}
	if !reflect.DeepEqual(st.Commands, want) {
		t.Fatalf("commands = %+v, want %+v (a name with a space is dropped)", st.Commands, want)
	}
}

func TestCommandsAreCleaned(t *testing.T) {
	var u sessionUpdate
	raw := `{"availableCommands":[{"name":"/plan\u001b[31m","description":"x"},{"name":"plan"},{"name":""},{"name":"` + strings.Repeat("a", 65) + `"}]}`
	if err := json.Unmarshal([]byte(raw), &u); err != nil {
		t.Fatal(err)
	}
	got := commands(u)
	if len(got) != 1 || got[0].Name != "plan" {
		t.Fatalf("commands = %+v, want one plan with the slash, escape and duplicate gone", got)
	}
}

func TestPermissionAllowOnce(t *testing.T) {
	s, w := start(t, "please ask first", "")
	var ask *Item
	eventually(t, "a permission request", func() bool { ask = find(w.list(), KindAsk); return ask != nil })
	if !s.Approval() || !s.Waiting() {
		t.Fatal("a pending request should count as waiting for approval")
	}
	if ask.Ask.Title != "npm test" || len(ask.Ask.Options) != 3 {
		t.Fatalf("ask = %+v", ask.Ask)
	}
	if err := s.Answer(ask.ID, "always", false); !errors.Is(err, ErrNeedsFresh) {
		t.Fatalf("always allow without a fresh check: err = %v", err)
	}
	if !s.AlwaysAllows(ask.ID, "always") || s.AlwaysAllows(ask.ID, "yes") {
		t.Fatal("AlwaysAllows is wrong")
	}
	if err := s.Answer(ask.ID, "bogus", false); !errors.Is(err, ErrNoSuchItem) {
		t.Fatalf("bogus option: err = %v", err)
	}
	if err := s.Answer(ask.ID, "yes", false); err != nil {
		t.Fatal(err)
	}
	if err := s.Answer(ask.ID, "yes", false); !errors.Is(err, ErrNoSuchAsk) {
		t.Fatalf("second answer: err = %v", err)
	}
	eventually(t, "the reply", func() bool {
		a := find(w.list(), KindAgent)
		return a != nil && a.Text == "All 12 tests pass."
	})
	items := w.list()
	tool := find(items, KindTool)
	if tool.Tool.Status != "completed" || tool.Tool.Output != "PASS 12 tests" || tool.Tool.Kind != "execute" {
		t.Fatalf("tool = %+v, want completed with escape codes removed", tool.Tool)
	}
	if p := find(items, KindPlan); p == nil || len(p.Plan) != 1 || p.Plan[0].Status != "completed" {
		t.Fatalf("plan = %+v, want one plan item updated in place", p)
	}
	if a := find(items, KindAsk); a.Ask.Chosen != "yes" {
		t.Fatalf("chosen = %q", a.Ask.Chosen)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.notes) == 0 || !w.notes[0].Approval {
		t.Fatalf("notes = %+v, want an approval note first", w.notes)
	}
}

func TestFullAccessAnswersForYou(t *testing.T) {
	s, w := startMode(t, "please ask first", "", "full")
	eventually(t, "the reply", func() bool {
		a := find(w.list(), KindAgent)
		return a != nil && a.Text == "All 12 tests pass."
	})
	a := find(w.list(), KindAsk)
	if a == nil || a.Ask.Chosen != "yes" || !a.Ask.Auto {
		t.Fatalf("ask = %+v, want allow once picked for you", a)
	}
	if s.Approval() {
		t.Fatal("an answered request still counts as waiting")
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, n := range w.notes {
		if n.Approval {
			t.Fatalf("notes = %+v, want no approval note", w.notes)
		}
	}
}

func TestAutoEditAllowsEditsButAsksForCommands(t *testing.T) {
	s, w := startMode(t, "write notes", "", "auto-edit")
	eventually(t, "the reply", func() bool {
		a := find(w.list(), KindAgent)
		return a != nil && a.Text == "I wrote the notes."
	})
	if a := find(w.list(), KindAsk); a == nil || a.Ask.Chosen != "yes" || !a.Ask.Auto {
		t.Fatalf("edit ask = %+v, want allowed for you", a)
	}

	s2, w2 := startMode(t, "ask", "", "auto-edit")
	eventually(t, "a permission request", func() bool { return s2.Approval() })
	if a := find(w2.list(), KindAsk); a.Ask.Chosen != "" || a.Ask.Auto {
		t.Fatalf("command ask = %+v, want it left for you", a.Ask)
	}

	// Supervised from now on: the next edit waits for you.
	s.SetPermissionMode("supervised")
	if err := s.Send("write more"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "a permission request", func() bool { return s.Approval() })
}

func TestAutoAnswer(t *testing.T) {
	opts := []Option{{ID: "always", Kind: "allow_always"}, {ID: "once", Kind: "allow_once"}, {ID: "no", Kind: "reject_once"}}
	cases := []struct {
		mode, kind string
		opts       []Option
		want       string
	}{
		{"full", "execute", opts, "once"},
		{"full", "fetch", opts, "once"},
		{"full", "switch_mode", opts, ""},
		{"full", "execute", []Option{{ID: "always", Kind: "allow_always"}}, ""},
		{"auto-edit", "edit", opts, "once"},
		{"auto-edit", "move", opts, "once"},
		{"auto-edit", "read", opts, "once"},
		{"auto-edit", "delete", opts, ""},
		{"auto-edit", "execute", opts, ""},
		{"auto-edit", "", opts, ""},
		{"supervised", "edit", opts, ""},
		{"", "read", opts, ""},
	}
	for _, c := range cases {
		if got := autoAnswer(c.mode, c.kind, c.opts); got != c.want {
			t.Errorf("autoAnswer(%q, %q) = %q, want %q", c.mode, c.kind, got, c.want)
		}
	}
}

func TestCancelAnswersOpenRequests(t *testing.T) {
	s, w := start(t, "ask", "")
	eventually(t, "a permission request", func() bool { return s.Approval() })
	if err := s.Cancel(); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the turn to end", func() bool { return s.Waiting() && !s.Approval() })
	if a := find(w.list(), KindAsk); a.Ask.Chosen != "cancelled" {
		t.Fatalf("chosen = %q", a.Ask.Chosen)
	}
}

func TestEditDiffIsRelative(t *testing.T) {
	s, w := start(t, "edit it", "")
	eventually(t, "the edit", func() bool { return s.Waiting() && find(w.list(), KindTool) != nil })
	tool := find(w.list(), KindTool).Tool
	if len(tool.Diffs) != 1 || tool.Diffs[0].Path != filepath.Join("src", "login.ts") || tool.Outside {
		t.Fatalf("diffs = %+v", tool.Diffs)
	}
	if tool.Diffs[0].Old != "res.cookie(sid)\n" || tool.Diffs[0].New != "res.clearCookie(sid)\n" {
		t.Fatalf("diff = %+v", tool.Diffs[0])
	}
}

func TestNoFileAccessForAgents(t *testing.T) {
	s, w := start(t, "fs please", "")
	eventually(t, "the reply", func() bool { return s.Waiting() && find(w.list(), KindAgent) != nil })
	if a := find(w.list(), KindAgent); a.Text != "Tessaly refused to read files for me." {
		t.Fatalf("agent says %q", a.Text)
	}
}

func TestBusyAndBadMessages(t *testing.T) {
	s, w := start(t, "slow", "")
	eventually(t, "the slow turn", func() bool { return find(w.list(), KindAgent) != nil })
	if err := s.Send("more"); !errors.Is(err, ErrBusy) {
		t.Fatalf("send while working: err = %v", err)
	}
	if err := s.Cancel(); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the cancel", func() bool { return s.Waiting() })
	for _, bad := range []string{"", "  ", "a\x00b", strings.Repeat("a", MaxMessage+1)} {
		if err := s.Send(bad); !errors.Is(err, ErrBadMessage) {
			t.Fatalf("Send(%.10q) err = %v", bad, err)
		}
	}
	if err := s.SetMode("auto"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the mode", func() bool { w.mu.Lock(); defer w.mu.Unlock(); return w.state.Mode == "auto" })
	if err := s.SetModel("large"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetModel("huge"); !errors.Is(err, ErrNoSuchItem) {
		t.Fatalf("unknown model: err = %v", err)
	}
}

func TestCrashLeavesANotice(t *testing.T) {
	s, w := start(t, "crash now", "")
	<-s.Done()
	if s.ExitCode() != 3 {
		t.Fatalf("exit code = %d", s.ExitCode())
	}
	eventually(t, "the notice", func() bool { return find(w.list(), KindNotice) != nil })
	n := find(w.list(), KindNotice)
	if !strings.Contains(n.Text, "code 3") || !strings.Contains(n.Text, "crashing as asked") {
		t.Fatalf("notice = %+v", n)
	}
}

func TestLogKeepsHistoryAndReopensSession(t *testing.T) {
	log := filepath.Join(t.TempDir(), "chat.jsonl")
	s, _ := start(t, "first", log)
	eventually(t, "the first turn", func() bool { return s.Waiting() })
	s.Stop(context.Background(), time.Second)

	items, sid, err := ReadLog(log)
	if err != nil || sid != "fake-1" || len(items) < 3 {
		t.Fatalf("ReadLog = %d items, %q, %v", len(items), sid, err)
	}
	info, err := os.Stat(log)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("log mode = %v, %v", info.Mode(), err)
	}

	s2, w2 := start(t, "second", log)
	eventually(t, "the second turn", func() bool {
		var n int
		for _, it := range w2.list() {
			if it.Kind == KindAgent {
				n++
			}
		}
		return s2.Waiting() && n == 2
	})
	for _, it := range w2.list() {
		if strings.Contains(it.Text, "replayed history") {
			t.Fatal("the replay from session/load must not show")
		}
	}
}

func TestClean(t *testing.T) {
	for in, want := range map[string]string{
		"plain":                          "plain",
		"a\x1b[31mred\x1b[0m":            "ared",
		"title\x1b]0;evil\x07 after":     "title after",
		"link\x1b]8;;http://x\x1b\\text": "linktext",
		"cr\r\nlf":                       "cr\nlf",
		"bell\x07 nul\x00":               "bell nul",
		"bad \xff utf8":                  "bad � utf8",
		"tab\tok":                        "tab\tok",
	} {
		if got := clean(in); got != want {
			t.Errorf("clean(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestReadLineSkipsHugeLines(t *testing.T) {
	r, w, _ := os.Pipe()
	go func() {
		_, _ = w.WriteString(strings.Repeat("x", MaxLine+10) + "\n{\"jsonrpc\":\"2.0\",\"method\":\"next\"}\n")
		_ = w.Close()
	}()
	c := newConn(nil)
	var got []string
	c.read(r, func(m message) { got = append(got, m.Method) })
	if len(got) != 1 || got[0] != "next" {
		t.Fatalf("got %v, want the huge line dropped and the next one read", got)
	}
}

func TestCleanPath(t *testing.T) {
	dir := "/w/repo"
	for in, want := range map[string]string{
		"/w/repo/src/a.ts": "src/a.ts",
		"/etc/passwd":      "/etc/passwd",
		"/w/repo/../x":     "/w/repo/../x",
		"rel/b.ts":         "rel/b.ts",
	} {
		got := cleanPath(in, dir)
		if got != want {
			t.Errorf("cleanPath(%q) = %q, want %q", in, got, want)
		}
	}
	if !outside("/etc/passwd") || outside("src/a.ts") || !outside("../x") {
		t.Error("outside is wrong")
	}
}
