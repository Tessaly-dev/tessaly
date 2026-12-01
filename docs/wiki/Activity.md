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
| `agent.tool`, `agent.turn` | `hooks.Receiver`, from the agent's own hooks (see below) |
| `agent.waiting` | `workspace.Manager.watchIdle`, when the agent prints nothing for `IdleAfter` (5 s) |
| `checkpoint.taken`, `checkpoint.restored` | `checkpoint.Taker`, see [Checkpoints](Checkpoints) |
| `pr.opened`, `pr.pushed` | `workspace.Manager.Ship` |
| `pr.checks`, `pr.state` | `checks.Watcher`, when the check result or the pull request state changes |

## Agent hooks

Agents run in a plain terminal, so Tessaly sees their tool calls only when the agent reports them. Claude Code does, through hooks:

1. When the agent's program is named `claude`, `workspace.Manager.withHooks` writes `~/.tessaly/hooks/workspace-<id>.json` (0600) with a `PostToolUse` and a `Stop` hook that run `'<path to tess>' hook`, and starts the agent with `--settings <that file>`. Claude Code merges it with your own settings.
2. Each run gets a random secret from `hooks.Receiver.Register`, passed in `TESSALY_HOOK_TOKEN` with the socket path in `TESSALY_HOOK_SOCKET`. The file holds no secret. The secret ends when the agent exits.
3. `tess hook` reads the hook's JSON from stdin and sends it, with the secret, to `~/.tessaly/run/hooks.sock`. It always exits 0, so it never blocks the agent. Messages over 256 KiB lose the tool output, which Tessaly does not log anyway.
4. The receiver checks the caller's OS user and the secret, then emits `agent.tool` with a one-line summary (`Ran go test ./...`, `Edited internal/x.go`) or `agent.turn`. Each run may add 120 events a minute. Data carries `source: agent`.

`agent.turn` also takes a checkpoint, so turns no longer depend on the 5 second quiet guess for Claude Code.

### Token usage per turn

At a `Stop` hook, `tess hook` reads the transcript Claude Code names in `transcript_path` (it runs as the agent's own user, so the daemon never opens a file the agent names). `hooks.TurnUsage` adds up every model reply since your last prompt, counting each reply once, since Claude Code repeats a reply's usage over several lines. It reads at most the last 64 MiB. `tess hook` sends the counts with the message, and the receiver checks them (no negative counts, a plain model name) before it adds them to `agent.turn`:

| Data key | Meaning |
|---|---|
| `model` | The model of the last reply |
| `input_tokens`, `output_tokens` | Fresh input and output tokens |
| `cache_read_tokens`, `cache_write_tokens` | Prompt cache reads and writes |

The summary shows the total, such as `claude finished its turn, 12.5k tokens, about $0.03`. Other agents keep working as before.

### Dollar estimate

`hooks.Receiver.Estimate` prices the turn with `prices.Table` when the event is emitted, and adds `cost_usd` (six decimals) to the data. A later price change does not touch older entries. The table has three layers, and the later wins:

1. `prices.Defaults`, list prices in US dollars per million tokens when the release was made. Update them in the same PR as any price change, with the source in the PR description.
2. Prices set in Settings, in the `prices` table of the store (`GET`, `PUT` and `DELETE /api/v1/prices/{model}`).
3. `[prices."<model>"]` in config.toml, with `input`, `output`, `cache_read` and `cache_write`. Settings shows these read-only.

A price covers every model name that starts with it, and the longest match wins, so `claude-opus-5` does not price `claude-opus-5-5`. `config.CheckPrice` checks every price from both places: a plain model name and prices from 0 to 10,000. A model with no price gets tokens and no estimate.

### Adding events

See "Activity events" in [CONTRIBUTING](https://github.com/tessaly-dev/tessaly/blob/main/CONTRIBUTING.md). In short: add the kind, emit it, label it in `web/src/activityApi.ts`, and test it. `TestKindsHaveLabels` checks every kind has a label.

## API

`GET /api/v1/workspaces/{id}/activity?before=<id>` returns up to 100 entries, newest first. `before` pages back.

The Activity tab (`web/src/Activity.tsx`) reloads the log every 2 seconds while open.
