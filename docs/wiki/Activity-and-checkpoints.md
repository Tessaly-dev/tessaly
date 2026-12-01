# Activity and checkpoints

How the activity log, the event bus and checkpoints work. For what users see, see [Activity and checkpoints](https://tessaly.dev/docs/activity/) in the user docs.

## The event bus

`internal/events` holds one `Bus` that the daemon makes at start. Features call `Bus.Emit` with an `Event`: the workspace, a `Kind` such as `agent.started`, a one-line `Summary` and a small `Data` map. `Emit`:

1. Replaces common secrets in the summary and data with `[redacted]` (`Redact`), and cuts each value at 1 KiB.
2. Writes the event to the `activity` table in `tessaly.db`. A failed write is logged and never fails the action.
3. Sends it to every subscriber without blocking. A subscriber more than 64 events behind misses events, with a warning in the log.

A nil `*Bus` drops events, so tests that do not care need not make one.

### Who emits what

| Kind | Emitted by |
| --- | --- |
| `workspace.created`, `workspace.failed`, `workspace.archived` | `workspace.Manager` |
| `agent.started`, `agent.resumed`, `agent.stopped`, `agent.exited` | `workspace.Manager` |
| `agent.waiting` | `workspace.Manager.watchIdle`, when the agent prints nothing for `IdleAfter` (5 s) |
| `checkpoint.taken`, `checkpoint.restored` | `checkpoint.Taker` |
| `pr.opened`, `pr.pushed` | `workspace.Manager.Ship` |
| `pr.checks`, `pr.state` | `checks.Watcher`, when the check result or the pull request state changes |

Agents run in a plain terminal, so Tessaly cannot see their tool calls, commands or cost. Those events will come from agents that report them, such as through ACP.

### Adding events

See "Activity events" in [CONTRIBUTING](https://github.com/tessaly-dev/tessaly/blob/main/CONTRIBUTING.md). In short: add the kind, emit it, label it in `web/src/activityApi.ts`, and test it. `TestKindsHaveLabels` checks every kind has a label.

## Checkpoints

`internal/checkpoint` subscribes to the bus. It takes a checkpoint on `agent.waiting` (the end of a turn), `agent.exited` and `agent.stopped`, and deletes a workspace's checkpoints on `workspace.archived`.

A checkpoint is a git commit made by `gitx.Snapshot`:

1. Copy the worktree's index to a private temp file, so git reuses its stat cache.
2. With `GIT_INDEX_FILE` pointing at the copy, run `git add --all`. `.gitignore` applies, and new files over 50 MiB are left out.
3. `git write-tree`, then `git commit-tree` with HEAD as parent and Tessaly as author.
4. `gitx.Keep` points `refs/tessaly/checkpoints/<workspace>/<commit>` at it.

The real index, HEAD, the stash and branches never change. When the tree matches the last checkpoint, nothing is stored. Each workspace keeps the newest 200. The `checkpoints` table holds the commit, tree and a count of files and lines changed since the one before.

### Restore

`POST /api/v1/workspaces/{id}/checkpoints/{cp}/restore`:

1. `workspace.Manager.WhileIdle` holds the run lock and refuses while an agent runs or a ship is in progress.
2. The taker saves the current files as a checkpoint ("before restore").
3. `gitx.Restore` reads that checkpoint's tree into a temp index and runs `git read-tree --reset -u <checkpoint>`, which rewrites changed files and deletes files that only exist now. Ignored files stay.
4. The taker saves the restored files as a checkpoint ("restored"), so the next turn counts its changes from here.

The reply is the "before restore" checkpoint, which the UI offers as Undo.

## API

| Route | What it does |
| --- | --- |
| `GET /api/v1/workspaces/{id}/activity?before=<id>` | Up to 100 entries, newest first. `before` pages back |
| `GET /api/v1/workspaces/{id}/checkpoints` | Every checkpoint, newest first, with its changes in words |
| `POST /api/v1/workspaces/{id}/checkpoints/{cp}/restore` | Restore, as above. `409` while an agent runs, `404` for another workspace's checkpoint |

The Activity tab (`web/src/Activity.tsx`) reloads the log every 2 seconds while open.
