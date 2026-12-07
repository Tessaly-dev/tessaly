# Secrets

How Tessaly keeps secrets, such as an API key for an issue tracker. Tessaly reuses your own CLI sign-ins where it can (`gh`, git credentials) and stores nothing for them. A secret is stored only where no official CLI exists.

## The secret store

`internal/secret` is the one place secrets live. Features call the `secret.Store` interface:

- `Get(ctx, name)` returns the secret, or `""` if there is none
- `Set(ctx, name, value)` saves it, replacing any older value
- `Delete(ctx, name)` removes it

Names are 1 to 64 of `[a-z0-9-]`, such as `linear-api-key` or `push-vapid-key`. Values are 1 to 4096 bytes on one line, with no NUL byte.

Secrets are write-only from the API. A feature reads its secret inside the daemon, and the UI only learns whether one is saved. A route that saves a secret should need a fresh passkey check once a passkey exists (`RequireFreshIfPasskeys`).

## Local backend

`secret.Local` is the backend `tess serve` uses:

1. the OS keychain, under the service `tessaly` with the secret's name as the account: the macOS Keychain (through `/usr/bin/security -i`, so the value goes on stdin, never in the process list) or the Secret Service over D-Bus on desktop Linux, through [go-keyring](https://github.com/zalando/go-keyring)
2. where there is no keychain, as in Docker, WSL2 or on a Pi, a file `~/.tessaly/secrets/<name>` with mode 0600 in a 0700 folder. The file is written to a temp file and renamed into place, so it never follows a symlink.

Saving to the keychain removes any older copy in a file. Set `TESSALY_KEYCHAIN=off` to use files only. Keychain entries are not tied to a data folder, so the e2e daemons set it, and so should any second Tessaly you run on the same account.

## Adding a backend

A backend, such as a vault, implements `secret.Store`. Features do not change.
