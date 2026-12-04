// SPDX-License-Identifier: Apache-2.0

// Package checkpoint snapshots each workspace's files so you can roll its
// code back to an earlier point. It takes a checkpoint when the agent ends
// a turn (reported by its hooks) or goes quiet, and when it stops, by listening on the
// event bus. A checkpoint is a git commit kept under refs/tessaly, so it
// costs only the files that changed. See gitx.Snapshot for what it holds.
package checkpoint

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"sync"

	"github.com/tessaly-dev/tessaly/internal/events"
	"github.com/tessaly-dev/tessaly/internal/gitx"
	"github.com/tessaly-dev/tessaly/internal/store"
	"github.com/tessaly-dev/tessaly/internal/workspace"
)

// Max is how many checkpoints one workspace keeps. Taking more drops the
// oldest.
const Max = 200

// Reasons a checkpoint was taken.
const (
	ReasonTurn    = "turn"
	ReasonExit    = "agent stopped"
	ReasonRestore = "before restore"
	ReasonUndone  = "restored"
)

// Taker takes and restores checkpoints.
type Taker struct {
	store  *store.Store
	bus    *events.Bus
	manage *workspace.Manager

	mu    sync.Mutex
	locks map[int64]*sync.Mutex
}

// New returns a Taker.
func New(s *store.Store, bus *events.Bus, m *workspace.Manager) *Taker {
	return &Taker{store: s, bus: bus, manage: m, locks: make(map[int64]*sync.Mutex)}
}

// Run takes checkpoints as events arrive, and drops a workspace's
// checkpoints once it is archived, until ctx ends.
func (t *Taker) Run(ctx context.Context) {
	ch, stop := t.bus.Subscribe()
	defer stop()
	for {
		select {
		case <-ctx.Done():
			return
		case e := <-ch:
			t.handle(ctx, e)
		}
	}
}

func (t *Taker) handle(ctx context.Context, e events.Event) {
	var err error
	switch e.Kind {
	case events.AgentWaiting, events.AgentTurnEnded:
		_, err = t.Take(ctx, e.Workspace, ReasonTurn)
	case events.AgentExited, events.AgentStopped:
		_, err = t.Take(ctx, e.Workspace, ReasonExit)
	case events.WorkspaceArchived:
		err = t.Forget(ctx, e.Workspace)
	default:
		return
	}
	if err != nil && !errors.Is(err, errNoWorktree) && ctx.Err() == nil {
		slog.Error("checkpoint", "workspace", e.Workspace, "event", e.Kind, "err", err)
	}
}

// errNoWorktree means the workspace has no files to snapshot.
var errNoWorktree = errors.New("the workspace has no worktree")

// Take snapshots workspace id. If nothing changed since its last
// checkpoint, it returns that one and takes no new one.
func (t *Taker) Take(ctx context.Context, id int64, reason string) (store.Checkpoint, error) {
	unlock := t.lock(id)
	defer unlock()
	ws, err := t.store.Workspace(ctx, id)
	if err != nil {
		return store.Checkpoint{}, err
	}
	switch workspace.State(ws.State) {
	case workspace.Creating, workspace.Archived, workspace.Failed:
		return store.Checkpoint{}, errNoWorktree
	}
	c, _, err := t.take(ctx, ws, reason)
	return c, err
}

// take snapshots ws and reports whether the checkpoint is new. The caller
// holds ws's lock.
func (t *Taker) take(ctx context.Context, ws store.Workspace, reason string) (store.Checkpoint, bool, error) {
	commit, tree, err := gitx.Snapshot(ctx, ws.Path, "tessaly checkpoint: "+reason)
	if err != nil {
		return store.Checkpoint{}, false, err
	}
	since := ws.Base
	last, err := t.store.LatestCheckpoint(ctx, ws.ID)
	switch {
	case err == nil && last.Tree == tree:
		return last, false, nil
	case err == nil:
		since = last.Commit
	case !errors.Is(err, store.ErrNotFound):
		return store.Checkpoint{}, false, err
	}

	if err := gitx.Keep(ctx, ws.Path, ref(ws.ID, commit), commit); err != nil {
		return store.Checkpoint{}, false, err
	}
	c := store.Checkpoint{WorkspaceID: ws.ID, Reason: reason, Commit: commit, Tree: tree}
	c.Files, c.Added, c.Removed, err = gitx.DiffStat(ctx, ws.Path, since, commit)
	if err != nil {
		slog.Warn("checkpoint: count changes", "workspace", ws.ID, "err", err)
	}
	if err := t.store.AddCheckpoint(ctx, &c); err != nil {
		return store.Checkpoint{}, false, err
	}
	t.bus.Emit(ctx, events.Event{Workspace: ws.ID, Kind: events.CheckpointTaken,
		Summary: fmt.Sprintf("Checkpoint %d: %s", c.ID, Describe(c)),
		Data:    map[string]string{"checkpoint": strconv.FormatInt(c.ID, 10), "reason": reason}})
	t.prune(ctx, ws)
	return c, true, nil
}

// Describe says in words what changed in c.
func Describe(c store.Checkpoint) string {
	switch c.Files {
	case 0:
		return "no file changes"
	case 1:
		return fmt.Sprintf("1 file changed (+%d −%d)", c.Added, c.Removed)
	}
	return fmt.Sprintf("%d files changed (+%d −%d)", c.Files, c.Added, c.Removed)
}

// Restore rolls the files of workspace id back to checkpoint cp. It first
// takes a checkpoint of the files as they are, and returns it, so you can
// undo the restore by restoring that one. HEAD, the branch and its commits
// stay as they are, and files that git ignores are not touched. It refuses
// while an agent runs.
func (t *Taker) Restore(ctx context.Context, id, cp int64) (store.Checkpoint, error) {
	target, err := t.store.Checkpoint(ctx, id, cp)
	if err != nil {
		return store.Checkpoint{}, err
	}
	var undo store.Checkpoint
	err = t.manage.WhileIdle(ctx, id, func(ws store.Workspace) error {
		unlock := t.lock(id)
		defer unlock()
		var err error
		undo, _, err = t.take(ctx, ws, ReasonRestore)
		if err != nil {
			return fmt.Errorf("save the files as they are: %w", err)
		}
		if err := gitx.Restore(ctx, ws.Path, undo.Commit, target.Commit); err != nil {
			return err
		}
		// Record the restored files too, so the next checkpoint counts its
		// changes from here.
		_, _, err = t.take(ctx, ws, ReasonUndone)
		return err
	})
	if err != nil {
		return store.Checkpoint{}, err
	}
	t.bus.Emit(ctx, events.Event{Workspace: id, Kind: events.CheckpointRestored,
		Summary: fmt.Sprintf("Restored checkpoint %d. Checkpoint %d holds the files from before", target.ID, undo.ID),
		Data:    map[string]string{"checkpoint": strconv.FormatInt(target.ID, 10), "undo": strconv.FormatInt(undo.ID, 10)}})
	return undo, nil
}

// Forget deletes every checkpoint of workspace id and its refs in the repo.
func (t *Taker) Forget(ctx context.Context, id int64) error {
	unlock := t.lock(id)
	defer unlock()
	ws, err := t.store.Workspace(ctx, id)
	if err != nil {
		return err
	}
	repo, err := t.store.Repo(ctx, ws.RepoID)
	if err != nil {
		return err
	}
	list, err := t.store.Checkpoints(ctx, id)
	if err != nil {
		return err
	}
	var errs []error
	for _, c := range list {
		if err := t.drop(ctx, repo.Path, c); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// prune drops the oldest checkpoints of ws past Max.
func (t *Taker) prune(ctx context.Context, ws store.Workspace) {
	list, err := t.store.Checkpoints(ctx, ws.ID)
	if err != nil || len(list) <= Max {
		return
	}
	for _, c := range list[Max:] {
		if err := t.drop(ctx, ws.Path, c); err != nil {
			slog.Warn("checkpoint: drop old", "workspace", ws.ID, "err", err)
		}
	}
}

func (t *Taker) drop(ctx context.Context, dir string, c store.Checkpoint) error {
	if err := gitx.DeleteRef(ctx, dir, ref(c.WorkspaceID, c.Commit)); err != nil {
		return err
	}
	return t.store.DeleteCheckpoint(ctx, c.ID)
}

// lock takes workspace id's lock and returns the function that frees it.
func (t *Taker) lock(id int64) func() {
	t.mu.Lock()
	l := t.locks[id]
	if l == nil {
		l = &sync.Mutex{}
		t.locks[id] = l
	}
	t.mu.Unlock()
	l.Lock()
	return l.Unlock
}

func ref(ws int64, commit string) string {
	return gitx.CheckpointRefPrefix + strconv.FormatInt(ws, 10) + "/" + commit
}
