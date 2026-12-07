# Scripts

How repo scripts work inside Tessaly. For how to use them, see [Scripts](https://tessaly.dev/docs/scripts/) in the user docs.

A repo can name four shell commands in `.tessaly/scripts.toml`, at the root of its main checkout:

```toml
setup = "pnpm install && cp \"$TESSALY_REPO_PATH/.env\" .env"
dev = "pnpm dev"
test = "pnpm test"
cleanup = "docker compose down"
```

- `setup` runs when a workspace is created, except one made from a fork's pull request. Someone outside the repo wrote that code, and setup often runs it (install scripts, for one), so the activity log says setup did not run and you press its button once you have looked.
- `dev`, `test` and `cleanup` run when you press their buttons on the workspace's Scripts tab. `setup` gets a button too, to run it again.

Every key is optional. Any other key is an error, so a typo shows on the Scripts tab instead of being ignored. `internal/scripts` reads, writes and hashes the file. `internal/workspace/scripts.go` runs the scripts.

## Trust

The file comes from the repo, so anyone who can change the repo can change it. Tessaly runs it only while its SHA-256 matches the hash stored for that repo in `repos.scripts_trusted`.

- The Scripts tab shows the file as it is and a **Trust these scripts** button. The button sends the hash of what you saw. The daemon refuses with `409` if the file changed since.
- Saving scripts from the UI writes the file and trusts it, since you wrote it.
- Any later change, from a pull, a teammate or an agent, makes the hash differ, so nothing runs until you trust it again.
- Trusting and saving need a fresh passkey check when you have a passkey, like adding an agent.

The hash is checked on every run, against the same bytes the command comes from, so the file cannot change between the check and the run.

## Running

A script runs as `/bin/sh -c <script>` under a pseudo-terminal, in the workspace folder, with the agent environment (see [Agents](Agents)) plus `TESSALY_REPO_PATH`, the repo's main checkout. That lets setup copy files git ignores, such as `.env`.

- A workspace runs one script at a time, apart from its agent. Another run replies `409` until it ends or you stop it.
- At most 16 scripts run at once across workspaces.
- Output goes to `~/.tessaly/logs/workspace-<id>.scripts.log` (mode 0600, capped at 64 MiB like transcripts) and streams over `GET /api/v1/workspaces/{id}/scripts/terminal`, which works like the agent terminal socket.
- Stop sends SIGTERM to the script's process group, then SIGKILL after 10 seconds. Archiving and `tess serve` shutting down stop it too.
- Each run emits `script.started` and `script.exited` on the event bus.
- The last run of each workspace is kept in memory only, so it is gone after a restart.

### Setup and the agent

When you start an agent while setup runs, the start is queued: the request replies `200` with the workspace still `ready`, and `script.queued` names the agent. When setup exits with code 0, the agent starts. When it fails, or you stop it, the agent does not start, and the activity log says why. A second start while one is queued replies `409`.

## API

All routes need a signed-in session.

| Method and path | Body | Reply |
| --- | --- | --- |
| `GET /api/v1/repos/{id}/scripts` | none | `200` with `{"exists", "scripts": {"setup", "dev", "test", "cleanup"}, "content", "hash", "trusted", "error"}`. `error` says what is wrong in a broken file |
| `PUT /api/v1/repos/{id}/scripts` | `{"setup": "...", "dev": "...", "test": "...", "cleanup": "..."}` | `200` with the file as above, trusted. `400` for a script over 4 KiB or with a NUL byte. Needs a fresh passkey check |
| `POST /api/v1/repos/{id}/scripts/trust` | `{"hash": "<sha256>"}` | `200` with the file, trusted. `409` if the file changed or is gone. Needs a fresh passkey check |
| `POST /api/v1/workspaces/{id}/scripts/{name}/run` | none | `200` with `{"name", "running"}`. `404` for a script the file lacks, `409` if untrusted, one runs already, or the workspace has no folder |
| `POST /api/v1/workspaces/{id}/scripts/stop` | none | `200` with the last run. `409` if none runs |
| `GET /api/v1/workspaces/{id}/scripts/terminal` | WebSocket | Script output, like the agent terminal. When none runs, the end of the log |

The workspace list carries the last run as `script: {"name", "running", "exitCode", "queued"}`.
