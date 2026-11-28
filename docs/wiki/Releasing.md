# Releasing

How maintainers cut a release. For how users install and verify Tessaly, see [Install](https://tessaly.dev/docs/install/) and [Verify downloads](https://tessaly.dev/docs/verify-downloads/) in the user docs.

Pushing a version tag starts the release workflow. It builds `tess` for Linux and macOS on amd64 and arm64, signs the files and uploads a draft GitHub release. A maintainer checks the draft and publishes it.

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

## Cut a release

1. Make sure `main` is green and holds everything for the release.
2. Start the release, either way:
   - From GitHub: on the Actions tab, open **Tag a release**, click **Run workflow**, keep the branch on `main`, enter the version such as `v0.1.0`, and run it. Leave **commit** empty to tag the head of `main`. It starts the Release workflow on the new tag.
   - From a terminal: tag the commit and push the tag.

     ```sh
     git switch main && git pull
     git tag -a v0.1.0 -m "v0.1.0"
     git push origin v0.1.0
     ```

   A version with a suffix, such as `v0.1.0-rc.1`, makes a pre-release.
3. Approve the Release run when it waits on the `release` environment, then wait for it to finish. It stops if the tagged commit is not on `main` or a `release/*` branch.
4. Open the draft on the releases page, read the notes, then publish it.
5. Add the release to the site's changelog in `src/data/changelog.ts` in [Tessaly-dev/tessaly.dev](https://github.com/Tessaly-dev/tessaly.dev): new features with a link to their docs page, and fixes, in plain words. Leave out CI, build and test changes, which the GitHub notes already list. The new version notice in Tessaly links to `tessaly.dev/changelog/#<tag>`, so add the entry when the release goes out. Which tag a channel offers comes from tag names alone, as [Updates](Updates) explains.

## Test with a release candidate, then promote it

1. Cut `v0.1.0-rc.1` from the head of `main` as above.
2. Install and use it for a few days.
3. If it holds up, run **Tag a release** with version `v0.1.0` and **commit** `v0.1.0-rc.1`. The full release then ships the same commit you tested, even if `main` has moved on. **Commit** also takes a full 40-character commit SHA.

GitHub does not let a workflow tag a commit whose workflow files differ from those on `main`. If any file in `.github/workflows/` changed since the rc, **Tag a release** stops and prints the commands to push the tag from a terminal instead:

```sh
git fetch --tags
git tag -a v0.1.0 -m v0.1.0 v0.1.0-rc.1^{commit}
git push origin v0.1.0
```

Pushing the tag starts the Release workflow in the same way.

## Fix a release candidate

Fixes go to `main` first, then onto a release branch, so `main` never misses a fix.

1. Create `release/0.1` from the rc commit, once per minor version:

   ```sh
   git push origin v0.1.0-rc.1^{commit}:refs/heads/release/0.1
   ```

2. Merge the fix to `main` by pull request as usual.
3. Cherry-pick it onto `release/0.1` in a new branch and open a pull request against `release/0.1`:

   ```sh
   git switch -c fix-rc release/0.1
   git cherry-pick -x <commit on main>
   git push origin fix-rc
   ```

4. After it merges, run **Tag a release** with version `v0.1.0-rc.2` and **commit** set to the full SHA of the head of `release/0.1`.
5. Test it, then promote it with version `v0.1.0` and **commit** `v0.1.0-rc.2`.

Later patch releases, such as `v0.1.1`, use the same branch.

Protect `release/*` with a branch ruleset that requires a pull request, the same as `main`, so nothing lands on a release branch without review.

If you reject the approval, the tag stays. Delete it with `git push origin :refs/tags/v0.1.0` before you try the same version again.

The image is public as soon as the workflow pushes it, because a draft release cannot hold it back. After the very first release, set the `tessaly` package to public in the org's package settings, since GHCR creates new packages as private.

The `release` environment in the repo settings gates the workflow. Add required reviewers there so each release waits for a second maintainer.

## Try a release build locally

You need [GoReleaser](https://goreleaser.com/install/) v2.

```sh
make snapshot
```

This writes the archives and `checksums.txt` to `dist/` and builds the image, without signing, pushing or uploading anything. It needs Docker with buildx. CI runs the same snapshot on every pull request that changes code or the release config, so a broken release config fails before a tag.

## Verify a release

After you publish, check the signatures and attestations the way users do, as in [Verify downloads](https://tessaly.dev/docs/verify-downloads/).

## Homebrew

Each full release updates the `tess` cask in [Tessaly-dev/homebrew-tap](https://github.com/Tessaly-dev/homebrew-tap), which users install with `brew install tessaly-dev/tap/tess`. The workflow writes to the tap with `HOMEBREW_TAP_TOKEN`, a fine-grained token that can only write the tap's contents, stored in the `release` environment. Without that secret, and for pre-releases, the tap is left alone. The tap points at the release files, so publish the draft soon after the workflow ends, or `brew install` gets a 404 until you do.

The macOS binaries are not notarized by Apple, so the cask clears the quarantine flag after Homebrew has checked the archive's SHA-256.

## Install script

`scripts/install.sh` installs the latest release, or the one in `TESS_VERSION`, into `~/.local/bin` (or `TESS_INSTALL_DIR`). It never uses sudo. Users run it from `main` with `curl ... | sh`, so a change to it reaches users as soon as it merges. It picks the archive for your OS and CPU, checks the cosign signature on `checksums.txt` when cosign is installed, and always checks the archive's SHA-256 before it installs. Set `TESS_REQUIRE_SIGNATURE=1` to stop when cosign is missing. `make test-install` runs its tests against a fake release, with no network.

## How the workflow stays safe

- It runs only on `v*` tags, and only for commits already on `main` or a `release/*` branch. **Tag a release** runs only from `main`, accepts only a plain version such as `v0.1.0`, accepts only a version tag or a full commit SHA as the commit, refuses a tag that exists, and passes its inputs through environment variables, never straight into a script.
- The workflow has no permissions by default. The release job gets `contents: write`, `packages: write`, `id-token: write` and `attestations: write`, and nothing else.
- Every action is pinned to a full commit SHA, and GoReleaser to an exact version.
- It uses no dependency caches, so a cache written by another workflow cannot reach a release.
- Signing is keyless through GitHub's OIDC token. There is no signing key to leak.
