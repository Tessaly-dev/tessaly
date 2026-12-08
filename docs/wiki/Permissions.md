# Permissions

Each workspace has a permission mode that says how much its agent may do without asking you. New workspaces start in the default from Settings, and you can change it per workspace.

| Mode | Value | Chat agents | Terminal agents |
| --- | --- | --- | --- |
| Supervised | `supervised` | Every permission request waits for you. | Flags for the agent's own "ask first" mode. |
| Auto-accept edits | `auto-edit` | Tessaly answers "allow once" for tool kinds `read`, `search`, `think`, `edit` and `move`. Commands, deletes, fetches and other kinds wait for you. | Flags for the agent's own "accept edits" mode. |
| Full access | `full` | Tessaly answers "allow once" for every kind but `switch_mode`. | Flags that skip the agent's prompts. |

## Where it lives

- `internal/agent/modes.go`: the mode names, `ValidMode`, and `WithMode`, which adds the flags for a known terminal agent. The flags go at the end of argv, or before a `--` argument. Programs are matched by file name: `claude` (`--permission-mode`), `codex` (`--sandbox` and `--ask-for-approval`, or `--dangerously-bypass-approvals-and-sandbox`), `gemini` (`--approval-mode`) and `aider` (`--yes-always` for full access only). Other programs keep their own settings. Flags already in a command stay.
- `internal/chat/session.go`: `autoAnswer` picks the `allow_once` option for a request the mode allows, and the ask item gets `chosen` and `auto: true`. No mode ever picks `allow_always`. A request with no `allow_once` option waits for you. `SetPermissionMode` changes the mode of a running chat from its next request.
- `internal/workspace/run.go`: `start` reads the workspace's mode, so start, resume and a start queued behind setup all use it. `SetPermissionMode` stores it, tells a running chat, and emits `agent.permissions`.
- `internal/store`: the `permission_mode` column on `workspaces` (migration 0016, `supervised` for workspaces from before), and the `permission_mode` setting for the default.

## API

| Route | Body | Reply |
| --- | --- | --- |
| `GET /api/v1/permissions` | | `{"mode": "supervised"}`, the default for new workspaces |
| `PUT /api/v1/permissions` | `{"mode": "auto-edit"}` | `200` with the mode. `400` for an unknown mode. `403` for `full` without a fresh passkey check when a passkey exists |
| `PUT /api/v1/workspaces/{id}/permissions` | `{"mode": "full"}` | `200` with the workspace. Same `400` and `403` rules |
| `POST /api/v1/workspaces` | `permissionMode` beside `repoId` and `name` | Empty means the default. `full` needs a fresh passkey check unless it is the default |

Changing the default never changes workspaces that exist. A workspace stores its own mode when it is created.

## UI

- `permissionsApi.ts` has the modes, their labels and hints, and the HTTP calls.
- `Permissions.tsx` has `ModeSelect`, `setMode` (asks `confirm` for a fresh passkey before full access) and `PermissionSettings`, the Settings section.
- `NewWorkspace.tsx` offers the mode under More options, and `WorkspacePage.tsx` in the Permissions card beside the tabs.
- `ChatView.tsx` shows an auto-answered ask as "Allowed by this workspace's permission mode".
- `e2e/permissions.spec.ts` covers the default, auto-accept edits and full access with `fakeacp`. Its `write` word asks to edit a file.
