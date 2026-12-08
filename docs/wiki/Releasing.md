# Releasing

How maintainers cut a release. For how users install and verify Tessaly, see [Install](https://tessaly.dev/docs/install/) and [Verify downloads](https://tessaly.dev/docs/verify-downloads/) in the user docs.

Pushing a version tag starts the release workflow. Tags come from a schedule, described below. Nightly builds of `main` are separate, see [Nightly builds](#nightly-builds). It builds `tess` for Linux and macOS on amd64 and arm64, signs the files and uploads a draft GitHub release. A maintainer checks the draft and publishes it.

## What a release holds

| File | What it is |
| --- | --- |
| `tess_<version>_<os>_<arch>.tar.gz` | The `tess` binary with the UI built in, plus `LICENSE` and `README.md`. One per `linux` or `darwin` and `amd64` or `arm64`. |
| `checksums.txt` | The SHA-256 of every archive |
| `checksums.txt.sigstore.json` | A keyless cosign signature of `checksums.txt`, made with the workflow's GitHub identity |
| `*.sbom.json` | An SPDX SBOM of each archive, made by syft |

The workflow also stores a build provenance attestation for every archive on GitHub.

It pushes a multi-arch image to `ghcr.io/tessaly-dev/tessaly`, tagged with the version and, for full releases, `latest`. The image is signed with cosign by digest, has a buildkit SBOM and a provenance attestation pushed next to it. The image comes from the `Dockerfile`: it runs as user `tess` (uid 1000), sets `TESSALY_HOME=/data` and starts `tess serve --listen 0.0.0.0 --port 7777`. Users run it as in [Docker](https://tessaly.dev/docs/docker/).

There is no native Windows build. Windows users run the Linux build in WSL2.

## The release schedule

Releases come from a schedule, and each one waits for a maintainer to approve it.

- **Every Monday**, if `main` has a `feat:` commit since the last minor release, the next minor release, such as `v0.2.0`, is tagged from the head of `main`. Its release branch, `release/0.2`, starts at the same commit. The first release branch also creates the `backport/beta` and `backport/stable` labels.
- **Every day**, each supported line whose release branch has new commits since its last tag gets the next patch release, such as `v0.2.1`. A day with no fixes releases nothing.
- **Two lines are supported**: the newest minor line is **beta**, and the one before it is **stable**. When `v0.3.0` ships, `0.3` becomes beta, `0.2` becomes stable and `0.1` gets no more releases. With only one line, it is both beta and stable.

The **Tag a release** workflow runs at 06:00 UTC each day. `tools/releaseplan` reads the tags and release branches and prints what to tag, and the workflow creates those tags and branches with the release bot. Each tag starts the **Release** workflow, which waits on the `release` environment until a maintainer approves it.

For each release:

1. Approve the Release run when it waits on the `release` environment, or reject it to skip that release. If you reject it, delete the tag with `git push origin :refs/tags/v0.2.1`, so the next run can tag that version again.
2. Open the draft on the releases page, read the notes, then publish it.
3. Add the release to the site's changelog in `src/data/changelog.ts` in [Tessaly-dev/tessaly.dev](https://github.com/Tessaly-dev/tessaly.dev): new features with a link to their docs page, and fixes, in plain words. Leave out CI, build and test changes, which the GitHub notes already list. The new version notice in Tessaly links to `tessaly.dev/changelog/#<tag>`, so add the entry when the release goes out. Which tag a channel offers comes from tag names alone, as [Updates](Updates) explains.

## Get a fix into a release

Fixes always merge to `main` first, so `main` never misses one.

1. Open the fix as a pull request against `main`, with a `fix:` title.
2. Add `backport/beta` to release it on the beta line, `backport/stable` for the stable line, or both. The workflow finds the branch itself: beta is the newest `release/*` branch and stable the one before it, so the labels never change when a new minor ships. With only one line, both labels mean that line.
3. When the pull request merges, the **Backport** workflow, which runs on each push to `main`, cherry-picks its commit onto a new branch and opens a pull request against the release branch. If the commit does not apply cleanly, it comments on the original pull request with the commands to do it by hand. If you add the label after the merge, start **Backport** by hand from the Actions tab with the pull request's number.
4. Review and merge the backport pull request. The next daily run releases it.

The `release branches` ruleset requires a pull request and passing checks on every `release/*` branch, so nothing lands there without review.

## Release by hand

On the Actions tab, open **Tag a release** and click **Run workflow** from `main`:

- Leave **version** empty to run today's schedule now. On a Monday it includes the minor release.
- Enter a **version**, such as `v0.3.0`, to tag the head of `main`.
- Enter a **version** and a **commit**, a full 40-character SHA, to tag a commit on `main` or a `release/*` branch.

There are no release candidates. To try changes before a release, use the beta channel or a nightly build.

A new minor version tagged by hand also gets its release branch. You can also push a tag from a terminal, which starts the Release workflow the same way:

```sh
git tag -a v0.3.0 -m v0.3.0 <commit>
git push origin v0.3.0
```

## The release bot

The scheduled tags and backport pull requests come from a GitHub App, the release bot, because `GITHUB_TOKEN` cannot do either: GitHub stops it from creating a ref on a commit whose workflow files differ from `main`'s, and pull requests it opens do not start CI.

To set it up once:

1. Create a GitHub App in the org settings, with no webhook, and these repository permissions: **Contents** read and write, **Pull requests** read and write, **Issues** read and write (for labels), **Workflows** read and write. Install it on `Tessaly-dev/tessaly` only.
2. Create a `release-bot` environment in the repo settings, with deployment branches limited to `main`.
3. In that environment, add the App's client ID as the variable `RELEASE_BOT_CLIENT_ID` and a private key as the secret `RELEASE_BOT_PRIVATE_KEY`.
4. In the repo's `release branches` ruleset, add the App to the bypass list with **Always allow**. The ruleset's pull request and status check rules otherwise stop the bot from creating a new `release/*` branch. The bot only creates branches there, and every fix still reaches them through a reviewed backport pull request.

Each workflow asks for a short-lived token with only the permissions it needs. The bot's tags still wait for approval in the `release` environment.

## Channels

Each release moves its channel's pointers:

| | stable | beta |
| --- | --- | --- |
| Install script | default, or `TESS_CHANNEL=stable` | `TESS_CHANNEL=beta` |
| Homebrew | `brew install tessaly-dev/tap/tess` | `brew install tessaly-dev/tap/tess@beta` |
| Docker | `ghcr.io/tessaly-dev/tessaly:stable` and `:latest` | `ghcr.io/tessaly-dev/tessaly:beta` |
| GitHub | the "latest" release | |

## Nightly builds

Every night at 02:00 UTC, if `main` has new commits, the **Nightly** workflow builds `main` with GoReleaser's snapshot mode. Versions look like `0.0.0-nightly.20261128.abc1234`, so a nightly never looks like a release. It:

- publishes a new pre-release on its own tag, such as `nightly-20261128-abc1234`. Releases are immutable once published, so the workflow creates a draft with every file and then publishes it, which creates the tag. It keeps the newest three nightlies and deletes older ones with their tags,
- pushes `ghcr.io/tessaly-dev/tessaly:nightly`,
- signs `checksums.txt` and the image with cosign and attests them, like a release.

Nightlies skip the approval in the `release` environment and never touch the Homebrew tap or the stable and beta channels. They are signed by `nightly.yml@refs/heads/main`, so the install script accepts that signature only when you ask for `TESS_CHANNEL=nightly`. Run **Nightly** from the Actions tab to build one now.

Every image also has its version tag, such as `:v0.2.1`. When a new minor ships, the Release workflow moves the stable cask, the `stable` and `latest` image tags and GitHub's latest release to the newest release of the previous line. Channels come from tag names only: `tools/releaseplan -channels` prints them, and the install script and the in-app update check use the same rule.

## Try a release build locally

You need [GoReleaser](https://goreleaser.com/install/) v2.

```sh
make snapshot
```

This writes the archives and `checksums.txt` to `dist/` and builds the image, without signing, pushing or uploading anything. It needs Docker with buildx. CI runs the same snapshot on every pull request that changes code or the release config, so a broken release config fails before a tag.

## Verify a release

After you publish, check the signatures and attestations the way users do, as in [Verify downloads](https://tessaly.dev/docs/verify-downloads/).

## Homebrew

Each full release updates the cask for its channel in [Tessaly-dev/homebrew-tap](https://github.com/Tessaly-dev/homebrew-tap): `tess` for stable and `tess@beta` for beta. They conflict, so a user has one at a time. The workflow writes to the tap with `HOMEBREW_TAP_TOKEN`, a fine-grained token that can only write the tap's contents, stored in the `release` environment. Without that secret the tap is left alone. The tap points at the release files, so publish the draft soon after the workflow ends, or `brew install` gets a 404 until you do.

The macOS binaries are not notarized by Apple, so the cask clears the quarantine flag after Homebrew has checked the archive's SHA-256.

## Install script

`scripts/install.sh` installs the newest stable release, the newest beta with `TESS_CHANNEL=beta`, or the version in `TESS_VERSION`, into `~/.local/bin` (or `TESS_INSTALL_DIR`). It never uses sudo. Users run it from `main` with `curl ... | sh`, so a change to it reaches users as soon as it merges. It finds the channel's version in the public releases feed, which lists the 10 newest releases, picks the archive for your OS and CPU, checks the cosign signature on `checksums.txt` when cosign is installed, and always checks the archive's SHA-256 before it installs. Set `TESS_REQUIRE_SIGNATURE=1` to stop when cosign is missing. `make test-install` runs its tests against a fake release, with no network.

## How the workflow stays safe

- It runs only on `v*` tags, and only for commits already on `main` or a `release/*` branch. Every release waits for approval in the `release` environment.
- **Tag a release** runs only from `main`, accepts only a plain version such as `v0.1.0`, accepts only a version tag or a full commit SHA as the commit, refuses a tag that exists, and passes its inputs through environment variables, never straight into a script.
- The release bot's key lives in the `release-bot` environment, which only `main` can use. **Backport** runs on pushes to `main` (and by hand from `main`), never on `pull_request_target`, which GitHub blocks by default on public repos. It only cherry-picks commits already on `main` and never builds or runs them.
- The workflow has no permissions by default. The release job gets `contents: write`, `packages: write`, `id-token: write` and `attestations: write`, and nothing else.
- Every action is pinned to a full commit SHA, and GoReleaser to an exact version.
- It uses no dependency caches, so a cache written by another workflow cannot reach a release.
- Signing is keyless through GitHub's OIDC token. There is no signing key to leak.
