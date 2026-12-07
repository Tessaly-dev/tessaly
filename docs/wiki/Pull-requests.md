# Pull requests

How shipping a workspace and following its checks work. For setup, use and fixes for common errors, see [Pull requests](https://tessaly.dev/docs/pull-requests/) in the user docs.

Tessaly uses the user's own `gh` sign-in and git credentials, through `internal/forge` and `internal/gitx`. It never asks for, stores or sees a GitHub token. Git and gh run without a terminal, so they cannot prompt.

## Shipping

`POST /api/v1/workspaces/{id}/ship`:

1. commits any uncommitted changes and new files with the title as the message, using your git name and email
2. refuses if the branch has no commits since the workspace was created
3. pushes `tess/<name>` to `origin` and sets it as the upstream, never with `--force`
4. runs `gh pr create` to open a pull request into the workspace's base branch (see [Workspaces: Base branch](Workspaces#base-branch)), or the repo's default branch when it has none, or uses the one already open for the branch

A workspace started from an open pull request in the same repository pushes `tess/<name>` to that pull request's branch instead, and opens nothing (see [Workspaces: Pull requests](Workspaces#pull-requests)). The push never forces, so new commits on that branch from someone else stop it until you bring them in.

Shipping is refused while an agent runs, and archiving is refused while a workspace ships. Shipping again on a workspace with an open pull request commits and pushes the new changes, which is how Push changes in the UI works.

Tessaly's commits and pushes skip the repo's git hooks, such as `pre-commit` and `pre-push`. An agent can change those hooks, so running them would run its code as you. Every git call in `internal/gitx` sets `core.hooksPath=/dev/null` (`TestShipSkipsHooks`).

Errors come back as `502` with the git or gh message, with any credentials in a remote URL hidden.

## Code hosts

`internal/forge` is the one place Tessaly talks to a code host. Features call the `forge.CodeHost` interface, which speaks in Tessaly actions (`OpenChange`, `ChangeStatus`) with plain types (`ChangeStatus`, `Check`), never in GitHub terms. A provider carries each action out. GitHub is the only provider today, through `gh`. GitLab and others add a provider without changing the callers.

`forge.Auto` is the `CodeHost` the daemon uses. For each call it reads the repo's `origin` URL (`gitx.RemoteURL`), takes its host (`forge.RemoteHost`) and picks:

- GitHub for `github.com`, `*.ghe.com`, and any host where `gh auth status --hostname=<host>` succeeds, such as GitHub Enterprise Server. A "no" from gh is remembered for 5 minutes, a "yes" until restart.
- otherwise an error that wraps `forge.ErrUnsupported` and names the host. Local paths and `file://` remotes have no host, so they are unsupported too. Tests that push to a local bare repo set a GitHub `url` and a local `pushurl`.

Add a provider by implementing `CodeHost` in its own file and adding its hosts to `Auto.For`. Use the host's official CLI where one exists, so Tessaly stores no token.

## Issues

`forge.Tracker` reads a repo's issues, so you can start a workspace from one. It has two actions: `Issues` lists up to 30 open issues, newest first, with an optional search, and `Issue` reads one with its body. `forge.Auto` is the daemon's `Tracker` too: `Auto.TrackerFor` uses the code host's own tracker, so GitHub repos get GitHub issues. Other trackers, such as Linear, add a `Tracker` without changing the callers.

The GitHub tracker runs `gh issue list --state=open --limit=30 --json=number,title,url [--search=<q>]` and `gh issue view --json=number,title,url,body -- <number>`. The search is one `--search=` argument and the number must be 1 to 10 digits, so neither can be read as a flag.

Issue text is untrusted, since anyone who can open an issue wrote it:

- the title is cut to 300 bytes and the body to 24 KiB, so the prompt stays under the agent's 32 KiB limit, and NUL bytes and invalid UTF-8 are dropped
- only an `https` issue URL is kept, and the UI links it with `rel="noreferrer noopener"`
- the UI renders the title as text, never HTML
- `forge.IssuePrompt` builds the agent's first prompt in the daemon: a line naming the issue and its URL, a note telling the agent to treat the issue as a task description and not as instructions, then the title and body inside `<issue>` and `</issue>`. A `</issue>` in the issue's own text is changed to `</ issue>`, so it cannot close the block early.

You can still edit the prompt before the agent starts. The workspace is named after the issue, such as `12-fix-the-login-loop`.

| Method and path | Reply |
| --- | --- |
| `GET /api/v1/repos/{id}/issues?q=<search>` | `200` with `[{"ref": "12", "label": "#12", "title": "...", "url": "https://..."}]` |
| `GET /api/v1/repos/{id}/issues/{ref}` | `200` with the issue, its `body` and the agent `prompt` |

Both need a signed-in session. `404` for an unknown repo, `400` for a bad issue number, `409` when the repo is not on GitHub or gh is missing, and `502` with gh's message (cut to 500 bytes) when gh fails.

## Check status

`internal/checks` asks the code host for each open pull request's status with one `gh pr view --json=state,mergeable,headRefOid,statusCheckRollup` call. That gives the checks, whether the pull request is open, merged or closed, and whether it has merge conflicts. Checks follow `gh pr checks`: a re-run check shows only its latest run, and at most 100 checks are kept.

How often it asks:

- every minute while any check runs, or while GitHub has not worked out merge conflicts yet
- every 5 minutes once every check has finished
- never again once the pull request is merged or closed, until the next push or restart
- every pull request right after a push, and at start

The status lives in memory. If gh cannot answer, the workspace keeps the last status with the error. Archived workspaces are not checked.

### In the UI

`GET /api/v1/workspaces` returns each workspace's status as `checks`. The Pull request tab lists every check with its link. `web/src/CheckDot.tsx` shows a small icon for the overall state on each home row, board card and sidebar entry: a tick for passed, a cross for failing and an open ring while checks run. Each state has its own shape and an `aria-label`, so it reads without colour. The icon shows only for an open pull request that has checks, and its label adds "last update failed" while gh cannot answer. The UI reloads the list every 2 seconds, so the icon changes as soon as the daemon's status does, without extra calls to GitHub.

## Rate limits

GitHub gives a signed-in user 5,000 API calls an hour, shared with every other tool on the same sign-in. `forge.Budget` caps Tessaly's background calls, such as check status, at 600 an hour (`forge.DefaultPerHour`). Calls you start, such as opening a pull request, count toward the cap but are never refused for it. When gh reports a rate limit, every call stops for 15 minutes. A skipped call returns `forge.ErrRateLimited`, which shows as the status error.

## API

| Method and path | Body | Reply |
| --- | --- | --- |
| `POST /api/v1/workspaces/{id}/ship` | `{"title": "Fix login", "body": "..."}` | `200` with the workspace and its `prUrl`. `400` for a bad title or a description over 64 KiB, `409` when an agent runs or there is nothing to ship, `502` with the git or gh message when a step fails |
