# Activity

How the activity log and the event bus work. For what users see, see [Activity](https://tessaly.dev/docs/activity/) in the user docs.

## The event bus

`internal/events` holds one `Bus` that the daemon makes at start. Features call `Bus.Emit` with an `Event`: the workspace, a `Kind` such as `agent.started`, a one-line `Summary` and a small `Data` map. `Emit`:

1. Replaces common secrets in the summary and data with `[redacted]` (`Redact`), and cuts each value at 1 KiB.
2. Writes the event to the `activity` table in `tessaly.db`. Each workspace keeps its newest 5000 entries. A failed write is logged and never fails the action.
3. Sends it to every subscriber without blocking. A subscriber more than 64 events behind misses events, with a warning in the log.

A nil `*Bus` drops events, so tests that do not care need not make one.

### Who emits what

| Kind | Emitted by |
| --- | --- |
| `workspace.created`, `workspace.failed`, `workspace.archived` | `workspace.Manager` |
| `agent.started`, `agent.resumed`, `agent.stopped`, `agent.exited` | `workspace.Manager` |
| `agent.waiting` | `workspace.Manager.watchIdle`, when the agent prints nothing for `IdleAfter` (5 s) |
| `checkpoint.taken`, `checkpoint.restored` | `checkpoint.Taker`, see [Checkpoints](Checkpoints) |
| `pr.opened`, `pr.pushed` | `workspace.Manager.Ship` |
| `pr.checks`, `pr.state` | `checks.Watcher`, when the check result or the pull request state changes |

Agents run in a plain terminal, so Tessaly cannot see their tool calls, commands or cost. Those events will come from agents that report them, such as through ACP.

### Adding events

See "Activity events" in [CONTRIBUTING](https://github.com/tessaly-dev/tessaly/blob/main/CONTRIBUTING.md). In short: add the kind, emit it, label it in `web/src/activityApi.ts`, and test it. `TestKindsHaveLabels` checks every kind has a label.

## API

`GET /api/v1/workspaces/{id}/activity?before=<id>` returns up to 100 entries, newest first. `before` pages back.

The Activity tab (`web/src/Activity.tsx`) reloads the log every 2 seconds while open.
