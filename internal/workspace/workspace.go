// SPDX-License-Identifier: Apache-2.0

// Package workspace creates and archives workspaces. A workspace is one task
// in one repo: a new branch named tess/<slug>, checked out in its own git
// worktree under ~/.tessaly/worktrees/<repo>/<slug>.
package workspace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/tessaly-dev/tessaly/internal/events"
	"github.com/tessaly-dev/tessaly/internal/forge"
	"github.com/tessaly-dev/tessaly/internal/gitx"
	"github.com/tessaly-dev/tessaly/internal/store"
)

// BranchPrefix starts every branch Tessaly makes.
const BranchPrefix = "tess/"

var slugRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,47}$`)

// ErrBadSlug means the slug is not 1 to 48 of [a-z0-9-], starting with a letter or digit.
var ErrBadSlug = errors.New("name must be 1 to 48 lower-case letters, digits or dashes, starting with a letter or digit")

// ErrBranchExists means the branch for the slug already exists in the repo.
// Tessaly never reuses a branch.
var ErrBranchExists = errors.New("a branch with this name already exists")

// ErrConflict means the request does not fit the workspace's current state.
var ErrConflict = errors.New("conflict")

// Manager creates and archives workspaces.
type Manager struct {
	store *store.Store
	// home is the data folder, ~/.tessaly.
	home string
	// root is the folder that holds every worktree, home/worktrees.
	root string

	// runMu guards runs and orders state changes of archive, start and
	// agent exit, so they cannot race.
	runMu sync.Mutex
	runs  map[int64]*run
	// shipping holds the workspaces that are committing, pushing or
	// opening a pull request. Guarded by runMu.
	shipping map[int64]bool
	// scripts holds the last script run of each workspace, running or
	// not. Guarded by runMu.
	scripts map[int64]*scriptRun
	// maxRuns caps how many agents run at once.
	maxRuns int
	// maxTranscript caps the size of one transcript file.
	maxTranscript int64
	// IdleAfter is how long a running agent stays quiet before it counts
	// as waiting. NewManager sets it to DefaultIdleAfter.
	IdleAfter time.Duration
	// Events gets what happens in each workspace, for the activity log.
	// Nil drops the events.
	Events *events.Bus
	// Hooks, when set, lets agents that support hooks report their tool
	// calls and turns. See hooks.go.
	Hooks *Hooks
}

// NewManager returns a Manager that keeps worktrees and transcripts in the
// data folder home.
func NewManager(s *store.Store, home string) *Manager {
	return &Manager{
		store: s,
		home:  home,
		root:  filepath.Join(home, "worktrees"),
		runs:  make(map[int64]*run),

		shipping: make(map[int64]bool),
		scripts:  make(map[int64]*scriptRun),

		maxRuns:       MaxRunning,
		maxTranscript: MaxTranscript,
		IdleAfter:     DefaultIdleAfter,
	}
}

// ValidSlug reports whether slug can name a workspace and its branch.
func ValidSlug(slug string) bool { return slugRE.MatchString(slug) }

// Create makes a branch and a worktree for a new workspace in repo, based on
// the repo's current HEAD.
func (m *Manager) Create(ctx context.Context, repo store.Repo, slug string) (store.Workspace, error) {
	return m.CreateFrom(ctx, repo, slug, "")
}

// ErrNoBase means the base branch is not one of the repo's branches.
var ErrNoBase = errors.New("the repository has no branch with that name. Pick one from the list")

// CreateFrom makes a branch and a worktree for a new workspace in repo,
// based on the tip of base, a local or remote-tracking branch as
// gitx.Branches lists it. An empty base means the repo's current HEAD.
// The workspace's pull request goes into base, or into the default branch
// when base is empty or on a remote other than Remote.
func (m *Manager) CreateFrom(ctx context.Context, repo store.Repo, slug, base string) (store.Workspace, error) {
	return m.create(ctx, repo, slug, func() (start, error) {
		if base == "" {
			commit, err := gitx.Head(ctx, repo.Path)
			if err != nil {
				return start{}, fmt.Errorf("the repo has no commit to branch from: %w", err)
			}
			return start{commit: commit}, nil
		}
		commit, remote, err := gitx.BranchCommit(ctx, repo.Path, base)
		if errors.Is(err, gitx.ErrNoBranch) {
			return start{}, ErrNoBase
		}
		if err != nil {
			return start{}, err
		}
		return start{commit: commit, from: base, baseBranch: gitx.TargetBranch(base, remote, Remote)}, nil
	})
}

// CreateFromChange makes a branch and a worktree for a new workspace in
// repo, based on the head of the open pull request ch. It fetches that
// head from Remote. Shipping pushes to the pull request's own branch, so
// the same pull request picks up the work. A pull request from a fork
// cannot be pushed to through Remote, so shipping one opens a new pull
// request into the default branch.
func (m *Manager) CreateFromChange(ctx context.Context, repo store.Repo, slug string, ch forge.Change) (store.Workspace, error) {
	return m.create(ctx, repo, slug, func() (start, error) {
		if err := gitx.CheckBranchName(ctx, repo.Path, ch.HeadBranch); err != nil {
			return start{}, err
		}
		if err := gitx.FetchPull(ctx, repo.Path, Remote, ch.Number, ch.HeadSHA); err != nil {
			return start{}, fmt.Errorf("%w #%d: %w", ErrFetch, ch.Number, err)
		}
		s := start{commit: ch.HeadSHA, from: fmt.Sprintf("pull request #%d", ch.Number), fork: ch.Fork}
		if !ch.Fork {
			s.pushBranch, s.prURL = ch.HeadBranch, ch.URL
		}
		return s, nil
	})
}

// ErrFetch means fetching a pull request's head failed. Its text, with
// credentials hidden, says why.
var ErrFetch = errors.New("could not fetch pull request")

// start is where a new workspace begins and where its work goes.
type start struct {
	// commit is the commit the branch starts at.
	commit string
	// from names it for the activity timeline, empty for HEAD.
	from string
	// baseBranch, pushBranch and prURL fill the workspace's fields.
	baseBranch, pushBranch, prURL string
	// fork is true when the code comes from a fork: someone who cannot
	// push to the repo wrote it, so setup must not run on it by itself.
	fork bool
}

// create checks slug, asks resolve where to start, then stores the
// workspace and makes its branch and worktree.
func (m *Manager) create(ctx context.Context, repo store.Repo, slug string, resolve func() (start, error)) (store.Workspace, error) {
	if !ValidSlug(slug) {
		return store.Workspace{}, ErrBadSlug
	}
	branch := BranchPrefix + slug
	exists, err := gitx.BranchExists(ctx, repo.Path, branch)
	if err != nil {
		return store.Workspace{}, err
	}
	if exists {
		return store.Workspace{}, ErrBranchExists
	}
	at, err := resolve()
	if err != nil {
		return store.Workspace{}, err
	}

	path, err := m.worktreePath(repo.Name, slug)
	if err != nil {
		return store.Workspace{}, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return store.Workspace{}, fmt.Errorf("create worktree folder: %w", err)
	}
	// Store the real path, as git reports it. On macOS, for example, the
	// temp folder sits behind a symlink.
	parent, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return store.Workspace{}, fmt.Errorf("resolve worktree folder: %w", err)
	}
	path = filepath.Join(parent, slug)

	// Store the row first: the unique (repo, slug) key stops two requests
	// from making the same workspace at once.
	ws := store.Workspace{RepoID: repo.ID, Slug: slug, Branch: branch, Base: at.commit, BaseBranch: at.baseBranch,
		PushBranch: at.pushBranch, PRURL: at.prURL, Path: path, State: string(Creating)}
	if err := m.store.AddWorkspace(ctx, &ws); err != nil {
		return store.Workspace{}, err
	}

	if err := gitx.AddWorktree(ctx, repo.Path, path, branch, at.commit); err != nil {
		return m.fail(ctx, ws, err)
	}
	ws, err = m.move(ctx, ws, Ready, "")
	if err != nil {
		return ws, err
	}
	m.Events.Emit(ctx, events.Event{Workspace: ws.ID, Kind: events.WorkspaceCreated,
		Summary: created(branch, repo.Name, at.from),
		Data:    map[string]string{"branch": branch, "base": at.commit, "from": at.from}})
	m.autoSetup(ctx, repo, ws, at.fork)
	return ws, nil
}

func created(branch, repo, from string) string {
	if from == "" {
		return "Created branch " + branch + " in " + repo
	}
	return "Created branch " + branch + " from " + from + " in " + repo
}

// Archive removes the workspace's worktree and keeps its branch. It refuses a
// worktree with uncommitted or untracked files.
func (m *Manager) Archive(ctx context.Context, repo store.Repo, ws store.Workspace) (store.Workspace, error) {
	// A dev server must not keep running in a folder that is gone.
	if err := m.StopScript(ctx, ws.ID); err != nil && !errors.Is(err, ErrNoScript) {
		return ws, err
	}
	m.runMu.Lock()
	defer m.runMu.Unlock()
	// Re-read under the lock, in case another request changed it.
	ws, err := m.store.Workspace(ctx, ws.ID)
	if err != nil {
		return ws, err
	}
	if err := checkMove(State(ws.State), Archived); err != nil {
		return ws, fmt.Errorf("%w: %w", ErrConflict, err)
	}
	if m.shipping[ws.ID] {
		return ws, fmt.Errorf("%w: the workspace is shipping", ErrConflict)
	}
	if s := m.scripts[ws.ID]; s != nil && s.running {
		return ws, fmt.Errorf("%w: a script is running", ErrConflict)
	}
	var ok bool
	// Only remove a path git lists as this repo's worktree. A failed create
	// may have left nothing, or something that is not ours.
	ok, err = gitx.HasWorktree(ctx, repo.Path, ws.Path)
	if err != nil {
		return ws, err
	}
	if ok {
		if err := gitx.RemoveWorktree(ctx, repo.Path, ws.Path); err != nil {
			return ws, err
		}
	}
	ws, err = m.move(ctx, ws, Archived, "")
	if err == nil {
		delete(m.scripts, ws.ID)
		m.Events.Emit(ctx, events.Event{Workspace: ws.ID, Kind: events.WorkspaceArchived,
			Summary: "Archived the workspace. The branch " + ws.Branch + " is kept"})
	}
	return ws, err
}

// Recover fixes workspaces that tess left behind when it stopped: Creating
// becomes Failed, and Running becomes Exited with an interrupted run. Call
// it once at startup, before serving requests.
func (m *Manager) Recover(ctx context.Context) error {
	list, err := m.store.Workspaces(ctx)
	if err != nil {
		return err
	}
	for _, ws := range list {
		var err error
		switch State(ws.State) {
		case Creating:
			_, err = m.move(ctx, ws, Failed, "tess stopped while creating this workspace")
		case Running:
			err = m.store.SetWorkspaceRun(ctx, ws.ID, ws.Agent, nil, EndInterrupted)
			if err == nil {
				_, err = m.move(ctx, ws, Exited, "tess stopped while the agent was running")
			}
			if err == nil {
				m.Events.Emit(ctx, events.Event{Workspace: ws.ID, Kind: events.AgentStopped,
					Summary: "tess stopped while " + ws.Agent + " was running",
					Data:    map[string]string{"agent": ws.Agent, "ended": EndInterrupted}})
			}
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (m *Manager) move(ctx context.Context, ws store.Workspace, to State, errText string) (store.Workspace, error) {
	if err := checkMove(State(ws.State), to); err != nil {
		return ws, err
	}
	if err := m.store.SetWorkspaceState(ctx, ws.ID, string(to), errText); err != nil {
		return ws, err
	}
	ws.State, ws.Error = string(to), errText
	return ws, nil
}

// fail marks ws as failed with cause and returns cause.
func (m *Manager) fail(ctx context.Context, ws store.Workspace, cause error) (store.Workspace, error) {
	ws, err := m.move(ctx, ws, Failed, cause.Error())
	m.Events.Emit(ctx, events.Event{Workspace: ws.ID, Kind: events.WorkspaceFailed, Summary: cause.Error()})
	if err != nil {
		return ws, errors.Join(cause, err)
	}
	return ws, cause
}

// worktreePath returns root/<repo>/<slug> and checks that it stays inside root.
func (m *Manager) worktreePath(repoName, slug string) (string, error) {
	p := filepath.Join(m.root, repoName, slug)
	rel, err := filepath.Rel(m.root, p)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return "", fmt.Errorf("worktree path %q leaves %q", p, m.root)
	}
	return p, nil
}

// WhileIdle runs fn on workspace id, fresh from the store, while no agent
// can start, ship or archive in it. It refuses with ErrConflict unless the
// workspace has a worktree and no agent runs there. Restoring a checkpoint
// uses it, so the agent cannot write files during the restore.
func (m *Manager) WhileIdle(ctx context.Context, id int64, fn func(store.Workspace) error) error {
	m.runMu.Lock()
	defer m.runMu.Unlock()
	ws, err := m.store.Workspace(ctx, id)
	if err != nil {
		return err
	}
	if s := State(ws.State); s != Ready && s != Exited {
		return fmt.Errorf("%w: stop the agent first", ErrConflict)
	}
	if m.shipping[id] {
		return fmt.Errorf("%w: the workspace is shipping", ErrConflict)
	}
	return fn(ws)
}
