# Linear

Linear is a built-in extension: its code ships in Tessaly, and it is off until you turn it on in **Settings, Extensions**. It lets you start a workspace from a Linear issue, the same way as from a GitHub issue (see [Pull requests: Issues](Pull-requests#issues)).

## How it works

Linear has no official CLI, so `internal/linear` calls Linear's GraphQL API (`https://api.linear.app/graphql`) with your personal API key in the `Authorization` header. It only reads:

- the list asks for up to 30 issues whose state type is not `completed` or `canceled`, most recently updated first. A team key, if set, keeps only that team's issues (`team.key eqIgnoreCase`). A search matches the title (`title containsIgnoreCase`), and a search that is an issue key, such as `ENG-12`, reads that issue.
- one issue is read by its key with `issue(id: "ENG-12")`

Search text, the team key and the issue key go in GraphQL variables, never into the query text. Issue keys must match `^[A-Za-z][A-Za-z0-9_]{0,9}-[1-9][0-9]{0,8}$` and team keys `^[A-Za-z][A-Za-z0-9_]{0,9}$`. Issues go through `forge.CleanIssue` and `forge.IssuePrompt` like GitHub issues, so the text is capped and marked as untrusted.

## Settings and the key

The settings `linear_enabled` and `linear_team` live in the `settings` table. The API key lives in the [secret store](Secrets) as `linear-api-key`. It is write-only: the API only says whether one is saved.

| Method and path | Body | Reply |
| --- | --- | --- |
| `GET /api/v1/extensions/linear` | none | `{"enabled": false, "team": "", "hasKey": false}` |
| `PUT /api/v1/extensions/linear` | `{"enabled": true, "team": "ENG"}` | the settings. Fresh passkey once one exists. `400` for a bad team key |
| `PUT /api/v1/extensions/linear/key` | `{"key": "lin_api_..."}` | the settings. Fresh passkey once one exists. `400` unless the key is 10 to 200 of `[A-Za-z0-9_-]` |
| `DELETE /api/v1/extensions/linear/key` | none | the settings |
| `GET /api/v1/linear/issues?q=<search>` | none | the issues. `409` when Linear is off, has no key or Linear refuses the key |
| `GET /api/v1/linear/issues/{key}` | none | the issue with its `body` and agent `prompt`. `400` for a bad key, `404` if Linear has no such issue |

Errors from Linear come back as `502`, cut to 500 bytes. They never hold the key.

## Testing

`TESSALY_LINEAR_URL` points the daemon at another API URL. It must be `https`, or `http` on `127.0.0.1` or `localhost`. The E2E test runs a fake Linear on this machine and sets `TESSALY_KEYCHAIN=off`, so the key goes to a file in the test's data folder.
