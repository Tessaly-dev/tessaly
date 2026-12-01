# Checkpoints

How checkpoints and restore work. For what users see, see [Checkpoints](https://tessaly.dev/docs/checkpoints/) in the user docs. Checkpoints listen on the event bus described in [Activity](Activity).

`internal/checkpoint` subscribes to the bus. It takes a checkpoint on `agent.waiting` (the end of a turn), `agent.exited` and `agent.stopped`, and deletes a workspace's checkpoints on `workspace.archived`.

A checkpoint is a git commit made by `gitx.Snapshot`:

1. Copy the worktree's index to a private temp file, so git reuses its stat cache.
2. With `GIT_INDEX_FILE` pointing at the copy, run `git add --all`. `.gitignore` applies, and new files over 50 MiB are left out.
3. `git write-tree`, then `git commit-tree` with HEAD as parent and Tessaly as author.
4. `gitx.Keep` points `refs/tessaly/checkpoints/<workspace>/<commit>` at it.

The real index, HEAD, the stash and branches never change. When the tree matches the last checkpoint, nothing is stored. Each workspace keeps the newest 200. The `checkpoints` table holds the commit, tree and a count of files and lines changed since the one before.

## Restore

`POST /api/v1/workspaces/{id}/checkpoints/{cp}/restore`:

1. `workspace.Manager.WhileIdle` holds the run lock and refuses while an agent runs or a ship is in progress.
2. The taker saves the current files as a checkpoint ("before restore").
3. `gitx.Restore` reads that checkpoint's tree into a temp index and runs `git read-tree --reset -u <checkpoint>`, which rewrites changed files and deletes files that only exist now. Ignored files stay.
4. The taker saves the restored files as a checkpoint ("restored"), so the next turn counts its changes from here.

The reply is the "before restore" checkpoint, which the UI offers as Undo.

## API

| Route | What it does |
| --- | --- |
| `GET /api/v1/workspaces/{id}/checkpoints` | Every checkpoint, newest first, with its changes in words |
| `POST /api/v1/workspaces/{id}/checkpoints/{cp}/restore` | Restore, as above. `409` while an agent runs, `404` for another workspace's checkpoint |

The UI shows checkpoints and Restore on the Activity tab (`web/src/Activity.tsx`).
