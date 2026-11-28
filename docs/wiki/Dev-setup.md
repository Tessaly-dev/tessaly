# Dev setup

You need Go 1.27 or newer, Node 20 or newer, pnpm 10 (run `corepack enable` once, Corepack ships with Node), git, and `golangci-lint` v2 for linting. macOS and Linux (amd64 or arm64) work. On Windows, work inside WSL2.

```sh
git clone https://github.com/tessaly-dev/tessaly.git
cd tessaly
make setup   # checks for Go, Node and pnpm, then UI dependencies from the lockfile
make test    # Go and UI unit tests
make check   # lint, type checks, tests and a build, as CI runs them
make e2e     # browser tests against bin/tess (run "pnpm exec playwright install chromium" in web/ once)
make dev     # build and run on http://127.0.0.1:7777
make snapshot  # release archives in dist/, needs GoReleaser (see Releasing)
```

For UI work, keep `make dev` running and start `pnpm dev` in `web/`. Vite serves the UI on `127.0.0.1:5173` and forwards `/healthz` and `/api`, including the terminal WebSocket, to the daemon. Sign in with the token from `~/.tessaly/token`. Passkeys work only on the daemon's own address, `http://localhost:7777`, not through Vite. To keep dev data apart from your real data, run the daemon with `TESSALY_HOME=/tmp/tessaly-dev`.

If `make setup` reports a missing or old tool, it prints the fix, such as `corepack enable` for pnpm. Run it again after the fix.

macOS file systems ignore letter case, Linux does not. Never add two paths that differ only in case, such as `Repos.tsx` and `repos.ts`: the build breaks on macOS while Linux CI passes. API modules take an `Api` suffix (`reposApi.ts`). `make lint` and CI run `scripts/check_case.sh` to catch a clash.

Every commit needs a DCO sign-off: `git commit -s`. Read [CONTRIBUTING.md](https://github.com/tessaly-dev/tessaly/blob/main/CONTRIBUTING.md) for the full rules and the security checklist.
