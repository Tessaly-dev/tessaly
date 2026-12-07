# Notifications

How push notifications work. For what users see and how to turn them on, see [Notifications](https://tessaly.dev/docs/notifications/) in the user docs.

## No Tessaly server

Tessaly uses the browser's own Web Push. The daemon sends each message straight to the push service of the browser that asked for it (Google's for Chrome, Mozilla's for Firefox, Apple's for Safari, Microsoft's for Edge on Windows), and the push service hands it to the browser. Nothing goes through a server run by the project.

- **Keys.** `internal/push` makes a VAPID key pair (RFC 8292, P-256) the first time anyone opens the Notifications settings or a message goes out. The private key lives in the secret store (see [Secrets](Secrets)) as `push-vapid-key`. Builds before v0.4.0 shipped kept it in the `settings` table as `push_vapid_key`, and `Keys` moves it on first use. Deleting the secret makes a new pair, and every browser must turn notifications on again.
- **Encryption.** Each message is encrypted for one browser with its `p256dh` and `auth` keys (RFC 8291, `aes128gcm`). The push service sees only ciphertext. `TestEncryptRFC8291` checks the example in the RFC.
- **Allowed hosts.** The daemon only posts to `https` URLs on `fcm.googleapis.com`, `updates.push.services.mozilla.com`, `*.push.apple.com` and `*.notify.windows.com`. It checks when a browser subscribes and again before each send, and follows no redirects.

## When a message goes out

`push.Notifier` listens on the event bus:

| Event | Message |
| --- | --- |
| `agent.waiting` | "<agent> is waiting for your reply", at most once every 2 minutes per workspace (`push.Quiet`), because a terminal agent goes quiet each time you pause |
| `agent.approval` | "<agent> is asking for your approval" |
| `agent.exited` | "Ready to review" for exit code 0, else "<agent> failed with exit code N" |
| `workspace.failed` | "The workspace could not be set up" |

Any event but `agent.waiting` resets the quiet time. The title is the workspace name. Messages never carry agent output or error text. Each message has the tag `workspace-<id>`, so a new one replaces the last for that workspace, and a `Topic` header so the push service keeps only the newest while a phone is offline. It expires after 12 hours (`TTL`).

After a send, the notifier emits `push.sent` on the bus, so the activity log shows it.

A browser whose push service answers 404 or 410 is removed.

## The browser side

- `web/public/sw.js` is the service worker. It shows the notification (silent while a Tessaly window is focused) and, on a click, focuses an open Tessaly window and posts `{type: "tessaly:open", workspace}` to it, or opens `/?workspace=<id>`. It caches nothing.
- `web/public/manifest.json` lets phones add Tessaly to the Home Screen. iPhone and iPad only offer push to a Home Screen app.
- Browsers only allow push on `https` or on `localhost`. A plain `http` public URL cannot get notifications, and Settings says so.
- Settings > Notifications (`web/src/Notifications.tsx`, `web/src/pushApi.ts`) turns push on or off for this browser, lists every browser, removes one, and sends a test. The browser's ID is kept in `localStorage` under `tessaly.last.pushBrowser`.

## API

Every route needs a signed-in session.

| Method and path | Body | Reply |
| --- | --- | --- |
| `GET /api/v1/push` | none | `200` with `{publicKey, browsers: [{id, label, createdAt}]}` |
| `POST /api/v1/push/browsers` | `{endpoint, keys: {p256dh, auth}, label}` | `200` with the saved browser, `400` for an unknown push service or bad keys, `409` when 20 browsers are subscribed already (the same endpoint can still renew) |
| `DELETE /api/v1/push/browsers/{id}` | none | `204`, or `404` |
| `POST /api/v1/push/test` | none | `200` with `{sent}`, or `502` when no browser took it |

The API never returns a browser's endpoint or keys.

## Tests

`TESSALY_PUSH_SERVICE` adds one more push service origin, such as `http://127.0.0.1:9000`, for tests or a self-hosted push service. It takes https, or http on `127.0.0.1` or `localhost`. `web/e2e/notifications.spec.ts` runs a fake push service, fakes the browser's subscription with keys the test made, and decrypts what the daemon sends.
