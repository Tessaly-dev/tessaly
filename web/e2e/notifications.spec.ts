// SPDX-License-Identifier: Apache-2.0
import { createDecipheriv, createECDH, hkdfSync, randomBytes } from "node:crypto";
import { createServer, type Server } from "node:http";
import type { AddressInfo } from "node:net";
import { expect, test } from "@playwright/test";
import { startDaemon, type Daemon } from "./daemon";
import { addRepo, go, newWorkspace, settings } from "./ui";

// A fake push service stands in for Google's or Mozilla's. The browser's
// subscribe call is faked to point at it, with keys made here, so the test
// can decrypt what the daemon sends, as a real browser would.
let daemon: Daemon;
let pushService: Server;
let endpoint: string;
const browserKey = createECDH("prime256v1");
browserKey.generateKeys();
const auth = randomBytes(16);
type Push = { title: string; body: string; workspace?: number; tag: string };
const received: Push[] = [];

test.beforeAll(async () => {
  pushService = createServer((req, res) => {
    const chunks: Buffer[] = [];
    req.on("data", (c: Buffer) => chunks.push(c));
    req.on("end", () => {
      if (req.headers["content-encoding"] !== "aes128gcm" || !String(req.headers.authorization).startsWith("vapid t=")) {
        res.statusCode = 400;
        res.end();
        return;
      }
      received.push(JSON.parse(decrypt(Buffer.concat(chunks)).toString("utf8")) as Push);
      res.statusCode = 201;
      res.end();
    });
  });
  await new Promise<void>((resolve) => pushService.listen(0, "127.0.0.1", resolve));
  const { port } = pushService.address() as AddressInfo;
  endpoint = `http://127.0.0.1:${port}/send/e2e`;
  daemon = await startDaemon(27_915, "", { TESSALY_PUSH_SERVICE: `http://127.0.0.1:${port}` });
});

test.afterAll(async () => {
  await daemon?.stop();
  pushService?.close();
});

// decrypt opens an RFC 8291 message with the browser's private key.
function decrypt(body: Buffer): Buffer {
  const salt = body.subarray(0, 16);
  const idlen = body[20];
  const serverKey = body.subarray(21, 21 + idlen);
  const shared = browserKey.computeSecret(serverKey);
  const info = Buffer.concat([Buffer.from("WebPush: info\0"), browserKey.getPublicKey(), serverKey]);
  const ikm = Buffer.from(hkdfSync("sha256", shared, auth, info, 32));
  const cek = Buffer.from(hkdfSync("sha256", ikm, salt, "Content-Encoding: aes128gcm\0", 16));
  const nonce = Buffer.from(hkdfSync("sha256", ikm, salt, "Content-Encoding: nonce\0", 12));
  const sealed = body.subarray(21 + idlen);
  const d = createDecipheriv("aes-128-gcm", cek, nonce);
  d.setAuthTag(sealed.subarray(sealed.length - 16));
  const plain = Buffer.concat([d.update(sealed.subarray(0, sealed.length - 16)), d.final()]);
  return plain.subarray(0, plain.length - 1); // drop the 0x02 delimiter
}

test("turns on notifications, sends a test and one when an agent waits", async ({ page, context }) => {
  await context.grantPermissions(["notifications"], { origin: daemon.url });
  const fake = {
    endpoint,
    p256dh: browserKey.getPublicKey("base64url"),
    auth: auth.toString("base64url"),
  };
  // The fake subscription lives in sessionStorage, so it survives a reload
  // as a real one would. Chrome's headless shell, which CI uses, reports
  // notifications as denied whatever the permission, so fake that too.
  await page.addInitScript((sub) => {
    Object.defineProperty(Notification, "permission", { get: () => "granted" });
    Notification.requestPermission = async () => "granted";
    const make = () => ({
      endpoint: sub.endpoint,
      toJSON: () => ({ endpoint: sub.endpoint, keys: { p256dh: sub.p256dh, auth: sub.auth } }),
      unsubscribe: async () => {
        sessionStorage.removeItem("fake-push");
        return true;
      },
    });
    PushManager.prototype.subscribe = async function () {
      sessionStorage.setItem("fake-push", "1");
      return make() as unknown as PushSubscription;
    };
    PushManager.prototype.getSubscription = async function () {
      return sessionStorage.getItem("fake-push") ? (make() as unknown as PushSubscription) : null;
    };
  }, fake);

  await page.goto(`${daemon.url}/#token=${daemon.token}`);
  await settings(page, "Notifications");
  await page.getByRole("button", { name: "Turn on for this browser" }).click();
  const list = page.getByRole("listitem").filter({ hasText: "this browser" });
  await expect(list).toContainText("Chrome on");

  await page.getByRole("button", { name: "Send a test notification" }).click();
  await expect(page.getByRole("status").filter({ hasText: "Sent a test" })).toHaveText("Sent a test to 1 browser.");
  expect(received.at(-1)).toMatchObject({ title: "Tessaly", tag: "test" });

  // The echo agent prints its task and then waits for input.
  await addRepo(page, daemon.repo);
  await newWorkspace(page, "notify-me", "say hello");
  await expect.poll(() => received.find((m) => m.body === "echo is waiting for your reply"), { timeout: 20_000 })
    .toMatchObject({ title: "notify-me", tag: expect.stringMatching(/^workspace-\d+$/) });
  const id = received.find((m) => m.title === "notify-me")?.workspace;
  expect(id).toBeGreaterThan(0);

  // A click on the notification opens /?workspace=<id>.
  await go(page, "Home");
  await page.goto(`${daemon.url}/?workspace=${id}`);
  await expect(page.getByRole("navigation", { name: "Breadcrumb" })).toContainText("notify-me");
  await expect(page).toHaveURL(`${daemon.url}/`);

  await settings(page, "Notifications");
  await page.getByRole("button", { name: "Turn off for this browser" }).click();
  await expect(page.getByRole("button", { name: "Turn on for this browser" })).toBeVisible();
  await expect(page.getByRole("listitem").filter({ hasText: "Chrome on" })).toHaveCount(0);
});
