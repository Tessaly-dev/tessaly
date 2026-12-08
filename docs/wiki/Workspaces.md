# Workspaces

How workspaces work inside Tessaly. For how to create, review and archive them, see [Workspaces](https://tessaly.dev/docs/workspaces/) in the user docs.

A workspace is one task in one repository, with its own git branch and worktree.

## Creating

Creating a workspace:

1. turns the name into lower-case letters, digits and dashes, up to 48 characters, such as `fix-login`
2. refuses if the branch `tess/<name>` already exists, because it never reuses a branch
3. creates `tess/<name>` from the repo's current `HEAD`, or from the base branch you picked
4. checks it out in a new worktree at `~/.tessaly/worktrees/<repo>/<name>`

The repo needs at least one commit.

If the repo has a setup script you trust, it runs once the worktree is ready. See [Scripts](Scripts).

### Base branch

**More options** on the new workspace page has a **Base branch** list, filled from `GET /api/v1/repos/{id}/branches`. It holds the repo's local branches and its remote-tracking branches, such as `origin/release`, as git already has them. Tessaly never fetches for this list. Leaving it on the current branch keeps the old behaviour.

`POST /api/v1/workspaces` takes the pick as `base`. The daemon accepts only a name that `git for-each-ref` lists, so a name can never be read as an option or a revision such as `HEAD~1`, and resolves it with `git rev-parse --verify --end-of-options`. A local branch wins over a remote-tracking one with the same name. Anything else gets a 400.

The workspace stores the branch its pull request goes into as `base_branch`: the local branch's name, or the name without `origin/` for an `origin` branch. A branch on another remote, or no pick, leaves it empty, which means the default branch. See `gitx.TargetBranch`.

### Pull requests

Under the base branch, **Start from a pull request** lists the repo's open pull requests (`GET /api/v1/repos/{id}/pulls`, `forge.Changes`, `gh pr list` on GitHub). `POST /api/v1/workspaces` takes the pick as `pr`, a number, and refuses `pr` and `base` together. The daemon reads the pull request again with `gh pr view`, which must say it is open, give an https URL, a full commit hash and a branch name `git check-ref-format` accepts. It then runs `git fetch --no-tags --no-write-fetch-head origin refs/pull/<n>/head`, makes no ref, and checks the reported commit arrived. If the pull request moved on in between, it asks you to try again.

The workspace branch `tess/<name>` starts at that commit. For a pull request from a branch in the same repository, the workspace stores the pull request's URL and its branch as `push_branch`, so **Ship** pushes to that branch and the same pull request updates. A pull request from a fork has no branch on `origin`, so its workspace ships like any other: a new pull request into the default branch.

### Issues

The new workspace page can start from an issue: **Start from an issue** lists the repo's open issues, and picking one fills in the task and the name. See [Pull requests: Issues](Pull-requests#issues) for how issues are read and why their text is marked as untrusted.

### Prompt links

A prompt link opens the new workspace page with a drafted task, such as `/?task=Fix+the+login+loop&repo=app&agent=claude&base=main`. Only `task` or `repo` is needed. `web/src/promptLink.ts` reads the query once, when the signed-in app first loads, and `App.tsx` then drops the four keys from the address bar with `history.replaceState`. A link opened while signed out waits in the address bar until you sign in. Leaving the page drops the draft.

Anyone can write a link, so the draft is untrusted:

- It only fills in the form. Nothing calls the API until you press **Create without starting** or **Create and start agent**, and a note at the top says the task came from a link.
- The task is plain text: control and text-direction characters are taken out, new lines and tabs stay, and it is cut to 8,000 characters (the daemon refuses prompts over 32 KiB anyway).
- `repo`, `agent` and `base` must look like names (`[\w.@+/-]`, up to 200 characters). The form uses them only when they match a repository, agent or branch you already have. Otherwise it keeps your usual choice and the note names what was missing.

There is no server side to prompt links: the daemon serves `/` as usual and the API sees the same requests as from a form filled in by hand.

## States

| State | Meaning |
| --- | --- |
| `creating` | The branch and worktree are being made |
| `ready` | The worktree exists and no agent has run yet |
| `running` | An agent runs in the worktree. See [Agents](Agents) |
| `exited` | The agent has exited. Its exit code shows next to the workspace |
| `failed` | A step failed. The error shows next to the workspace |
| `archived` | The worktree is gone. The branch stays |

Only these moves are allowed: `creating` to `ready` or `failed`, `ready` to `running`, `archived` or `failed`, `running` to `exited`, `exited` to `running` or `archived`, and `failed` to `archived`. The table lives in `internal/workspace/state.go`.

## The diff

The diff covers everything since the commit the workspace was created from: commits on its branch, staged and unstaged edits, and new files that git does not ignore. It loads only when the user asks, and stops at 1 MiB or 500 new files, with `truncated: true`. Tessaly runs `git diff` with `--no-ext-diff` and `--no-textconv`, so diff programs set in the repo's config never run.

## Archiving

Archiving stops a running script first. It runs `git worktree remove` without `--force`, so it refuses while the worktree has uncommitted or untracked files. The branch is kept. A repository with workspaces cannot be removed from Tessaly.

## API

All routes need a signed-in session.

| Method and path | Body | Reply |
| --- | --- | --- |
| `GET /api/v1/workspaces` | none | `200` with the list, newest first. Each running workspace also has `waiting`, see [Agents](Agents#waiting-for-you). A workspace that ran a script since tess started has `script`, see [Scripts](Scripts#api) |
| `POST /api/v1/workspaces` | `{"repoId": 1, "name": "fix-login"}` | `201` with the workspace. `400` for a bad name or unknown repo, `409` if the branch or name exists |
| `GET /api/v1/workspaces/{id}/diff` | none | `200` with `{"patch": "<unified diff>", "truncated": false}`. `409` if the workspace has no worktree |
| `POST /api/v1/workspaces/{id}/archive` | none | `200` with the workspace. `409` if it has changes, an agent runs, or it is already archived |
