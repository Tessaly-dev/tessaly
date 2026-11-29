# Your work

How the Home list and the Board group workspaces. For how to use them, see [Home and Board](https://tessaly.dev/docs/home-and-board/) in the user docs.

The UI works out each workspace's group in `web/src/attention.ts`, from the workspace list the API returns. Home lists groups in this order, most urgent first:

| Group | Rule |
| --- | --- |
| Waiting for your reply | `running` with `waiting: true` (see [Agents](Agents#waiting-for-you)), or `exited` with `ended: "interrupted"`. An interrupted run shows a Resume button when its agent has a `resume` command |
| Ready to review | `exited` with `ended: "stopped"` or exit code 0, or `ready` with an open pull request. The line under it shows the CI check status, see [Pull requests](Pull-requests#check-status) |
| Failed | `failed`, or `exited` with another code |
| Working | `running` and not waiting |
| Not started | `creating`, or `ready` with no pull request |

Archived workspaces do not show on Home, and empty groups are hidden. The UI polls `GET /api/v1/workspaces` every 2 seconds.

"Waiting for your reply" is a guess, because the generic adapter cannot read what the agent prints.

Each row has one action button from `nextStep()`, which also picks the workspace tab it opens: Reply (Agent), Review changes (Changes), See pull request (Pull request), See output, Watch and Start agent (Agent). A run that tess cut off shows Resume instead when its agent has a `resume` command. The sidebar badge on Home counts the workspaces waiting for a reply, ready to review or failed.

## Board

Home has a List and a Board view, and the browser remembers the last one (`localStorage`, key `tessaly.last.view`). The Board shows every workspace as a card in a column for its group, plus an Archived column. Clicking a card opens the workspace. Archived cards do not open.

## UI layout

`web/src/App.tsx` holds the shell: a sidebar with Search or jump to, New workspace, Home, Repositories, Settings and up to 8 active workspaces, and one page at a time on a framed panel. Each page starts with a `header.page-head`, a sticky bar for its title and actions; the rest of the page gets the side margins from `.page > :not(.page-head)`. Below 48rem wide the sidebar becomes a bottom menu. Pages:

| Page | File | Notes |
| --- | --- | --- |
| Home | `Home.tsx`, `Board.tsx`, `FirstRun.tsx` | `FirstRun` shows the setup steps while there is no workspace |
| Workspace | `WorkspacePage.tsx` | Tabs: Agent (`AgentPanel.tsx`), Changes (`Changes.tsx`, loads the diff when it opens), Pull request (`Ship.tsx`) |
| New workspace | `NewWorkspace.tsx` | One form: task, repository, agent. The name comes from the task (`nameFromTask`) |
| Repositories | `Repos.tsx` | Stays mounted, so other pages have the repo list |
| Settings | `Settings.tsx` | Sections: Agents, Sign-in and passkeys, Updates |

Keyboard shortcuts live in one `keydown` listener in `SignedIn`:

| Keys | Action |
| --- | --- |
| Ctrl+K or Cmd+K, or / | Command bar (`CommandBar.tsx`). Ctrl+K is skipped inside `.terminal`, which needs it |
| C or N | New workspace |
| G then H, B, R or S | Home, board, Repositories, Settings. The second key must come within a second |
| ? | Keyboard shortcuts dialog (`Shortcuts` in `CommandBar.tsx`) |

Single-key shortcuts do nothing while focus is in a field, the terminal or an open dialog. The command bar's commands are built in `SignedIn`; add a command there when you add a page. The list in the shortcuts dialog is `shortcuts` in `CommandBar.tsx`, so keep it and the user docs in step.

The last agent and repository used are kept in `localStorage` (`tessaly.last.agent`, `tessaly.last.repo`) by `web/src/remember.ts`. Storage can be blocked, so a failure just forgets.

Colours are CSS variables at the top of `web/src/styles.css`, with a dark set under `prefers-color-scheme: dark`. Each stage has a text and a background colour (`--input-fg`, `--input-bg` and so on) that pass 4.5:1 contrast. Buttons are plain by default; give the one main action per view `className="primary"`.
