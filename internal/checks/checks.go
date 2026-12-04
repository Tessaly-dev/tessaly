// SPDX-License-Identifier: Apache-2.0

// Package checks keeps the status of each workspace's pull request up to
// date: its CI checks, whether it merged or closed, and whether it has merge
// conflicts. It asks the code host often while checks run, less often once
// they settle, and not at all once the pull request merged or closed. It
// keeps the answers in memory.
package checks

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/tessaly-dev/tessaly/internal/events"
	"github.com/tessaly-dev/tessaly/internal/forge"
	"github.com/tessaly-dev/tessaly/internal/store"
)

// DefaultEvery is how often the watcher asks while checks run.
const DefaultEvery = time.Minute

// settledTimes is how many times longer the watcher waits once every check
// has finished.
const settledTimes = 5

// Summary is the status of one pull request.
type Summary struct {
	// State is "pass" when every check passed or was skipped, "fail" when
	// any failed or was cancelled, "pending" while any runs, and "none"
	// when there are no checks.
	State  string        `json:"state"`
	Checks []forge.Check `json:"checks"`
	// PRState is "open", "merged" or "closed".
	PRState string `json:"prState,omitempty"`
	// Mergeable is "yes", "conflict" or "unknown".
	Mergeable string `json:"mergeable,omitempty"`
	// Error says why the last update failed. The previous status stays.
	Error     string    `json:"error,omitempty"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Summarize returns the overall state of list.
func Summarize(list []forge.Check) string {
	if len(list) == 0 {
		return "none"
	}
	pending := false
	for _, c := range list {
		switch c.Bucket {
		case "fail", "cancel":
			return "fail"
		case "pending":
			pending = true
		}
	}
	if pending {
		return "pending"
	}
	return "pass"
}

// entry is a workspace's last summary and when to ask again.
type entry struct {
	summary Summary
	prURL   string
	next    time.Time
}

// Watcher polls the pull request of every workspace that has one and is
// not archived.
type Watcher struct {
	store *store.Store
	forge forge.CodeHost
	every time.Duration
	kick  chan struct{}
	now   func() time.Time

	mu   sync.Mutex
	byID map[int64]entry

	// Events gets changes in check results and pull request state, for
	// the activity log. Nil drops them.
	Events *events.Bus
}

// New returns a Watcher that asks f every interval while checks run.
func New(s *store.Store, f forge.CodeHost, every time.Duration) *Watcher {
	return &Watcher{store: s, forge: f, every: every, kick: make(chan struct{}, 1), now: time.Now, byID: make(map[int64]entry)}
}

// Get returns the last known status of workspace id's pull request.
func (w *Watcher) Get(id int64) (Summary, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	e, ok := w.byID[id]
	return e.summary, ok
}

// Kick asks for an update of every pull request soon, such as after a
// push.
func (w *Watcher) Kick() {
	select {
	case w.kick <- struct{}{}:
	default:
	}
}

// Run asks for the pull requests that are due every interval, and for all
// of them at start and on Kick, until ctx ends.
func (w *Watcher) Run(ctx context.Context) {
	t := time.NewTicker(w.every)
	defer t.Stop()
	all := true
	for {
		w.update(ctx, all)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			all = false
		case <-w.kick:
			all = true
		}
	}
}

// Update asks once for every workspace with a pull request, one at a time,
// and forgets workspaces that no longer have one.
func (w *Watcher) Update(ctx context.Context) { w.update(ctx, true) }

// update asks for every pull request when all is set, and otherwise only
// for those that are due.
func (w *Watcher) update(ctx context.Context, all bool) {
	list, err := w.store.Workspaces(ctx)
	if err != nil {
		slog.Error("checks: list workspaces", "err", err)
		return
	}
	keep := make(map[int64]bool)
	for _, ws := range list {
		if ws.PRURL == "" || ws.State == "archived" || ctx.Err() != nil {
			continue
		}
		keep[ws.ID] = true
		w.mu.Lock()
		e, known := w.byID[ws.ID]
		w.mu.Unlock()
		if known && e.prURL != ws.PRURL {
			e, known = entry{}, false
		}
		if known && !all && w.now().Before(e.next) {
			continue
		}
		before := e.summary
		e = w.ask(ctx, ws, e)
		if known {
			w.report(ctx, ws.ID, before, e.summary)
		}
		w.mu.Lock()
		w.byID[ws.ID] = e
		w.mu.Unlock()
	}
	w.mu.Lock()
	for id := range w.byID {
		if !keep[id] {
			delete(w.byID, id)
		}
	}
	w.mu.Unlock()
}

// checkWords describe each check state in the activity log.
var checkWords = map[string]string{
	"pass":    "Checks passed",
	"fail":    "Checks failed",
	"pending": "Checks are running",
	"none":    "The pull request has no checks",
}

// report emits the changes between two summaries of workspace id. A failed
// update keeps the old state, so it reports nothing.
func (w *Watcher) report(ctx context.Context, id int64, before, after Summary) {
	if after.State != before.State && before.State != "" && after.State != "" {
		w.Events.Emit(ctx, events.Event{Workspace: id, Kind: events.PRChecksChanged, Summary: checkWords[after.State],
			Data: map[string]string{"state": after.State}})
	}
	if after.PRState != before.PRState && before.PRState != "" && after.PRState != "" {
		w.Events.Emit(ctx, events.Event{Workspace: id, Kind: events.PRStateChanged, Summary: "The pull request is " + after.PRState,
			Data: map[string]string{"state": after.PRState}})
	}
}

// ask fetches one pull request's status and works out when to ask again.
func (w *Watcher) ask(ctx context.Context, ws store.Workspace, e entry) entry {
	now := w.now()
	e.prURL = ws.PRURL
	status, err := w.forge.ChangeStatus(ctx, ws.Path, ws.PRURL)
	if err != nil {
		e.summary.Error = err.Error()
		e.summary.UpdatedAt = now.UTC()
		e.next = now.Add(w.every)
		return e
	}
	e.summary = Summary{
		State:     Summarize(status.Checks),
		Checks:    status.Checks,
		PRState:   status.State,
		Mergeable: status.Mergeable,
		UpdatedAt: now.UTC(),
	}
	switch {
	case status.State != "open":
		// A merged or closed pull request does not change. Only a Kick
		// or a restart asks again.
		e.next = now.Add(100 * 365 * 24 * time.Hour)
	case e.summary.State == "pending" || status.Mergeable == "unknown":
		e.next = now.Add(w.every)
	default:
		e.next = now.Add(settledTimes * w.every)
	}
	return e
}
