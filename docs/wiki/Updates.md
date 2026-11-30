# Updates

How the new version notice works. For what users see and how to turn it off, see [Updates](https://tessaly.dev/docs/updates/) in the user docs.

## The check

`internal/updates` runs in the daemon. Once at start and then every 24 hours, it sends one GET to the GitHub API: `https://api.github.com/repos/Tessaly-dev/tessaly/releases?per_page=100`, on every channel. The request has `User-Agent: tessaly` and nothing else about the install: no version, no cookie, no token. The browser never talks to GitHub.

A failed check is silent and keeps the last answer, so an offline machine shows no notice and no error. The answer lives in memory only, so a restart checks again.

Builds whose version is not semver, such as `dev` from a plain `go build`, never check.

## Channels

Channels come from tag names only. The GitHub pre-release flag is not used.

- Tags with a pre-release part, such as `v0.2.0-rc.1`, and drafts never count.
- **beta** is the highest `vX.Y.Z` tag.
- **stable** is the highest `vX.Y.Z` tag whose `X.Y` is lower than beta's. When only one minor line exists, stable equals beta.

- **nightly** takes the newest published release whose tag looks like `nightly-20261128-abc1234` and reads the short commit from the tag. Nightly builds report a version like `v0.0.0-nightly.20261128.abc1234`, and the build is out of date when its short commit differs. A release build on the nightly channel always sees the notice, so it can move to nightly. Nightly tags are not `v*` tags, so stable and beta never count them.

`Pick` holds the stable and beta rule, and `TestPick` covers it. `TestNightly` covers nightly. The release process follows the same scheme, so change both together.

The notice shows when the channel's tag is newer than the running version by semver. Someone on `v0.2.0` with the stable channel on `v0.1.4` sees nothing.

## Turning it off

Two switches, and both must be on for checks to run:

- `config.toml`: `[updates] check = false` stops every check. The UI shows the switch off and locked. `channel = "beta"` or `"nightly"` picks another channel. The default is stable.
- The UI switch in Settings, stored as `update_check = off` in the `settings` table of `tessaly.db`. No row means on.

Dismissing the notice is per browser: the UI keeps the dismissed version in `localStorage` under `tessaly.updateDismissed`, and a newer version shows again.

## API

Both routes need a signed-in session.

| Method and path | Body | Reply |
| --- | --- | --- |
| `GET /api/v1/updates` | none | `200` with `{enabled, locked, channel, current, latest, available, changelogUrl}` |
| `PUT /api/v1/updates` | `{"enabled": true}` | `200` with the new status, `400` without `enabled`, `409` when `config.toml` turned checks off |

`changelogUrl` is `https://tessaly.dev/changelog/#<tag>`, or `https://github.com/Tessaly-dev/tessaly/releases?q=nightly&expanded=true` on nightly, built by the daemon. On nightly, `latest` is the short commit. The UI only links to those two addresses.

## Tests

`TESSALY_UPDATE_URL` moves the API base, such as `http://127.0.0.1:9000`, for tests. It takes https, or http on `127.0.0.1` or `localhost`. The E2E helper sets it to a closed port for every spec, and `web/e2e/updates.spec.ts` serves a fake `/releases`.
