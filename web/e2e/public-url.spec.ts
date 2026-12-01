// SPDX-License-Identifier: Apache-2.0
import { expect, test } from "@playwright/test";
import { startDaemon, type Daemon } from "./daemon";
import { addRepo, newWorkspace, settings } from "./ui";

const port = 47_906;
const publicURL = `http://tess.test:${port}`;
let daemon: Daemon;

// The browser resolves tess.test to this machine, as a VPN name would. It
// skips any proxy from the environment, which would not know tess.test.
test.use({
  launchOptions: {
    args: ["--host-resolver-rules=MAP tess.test 127.0.0.1", "--no-proxy-server"],
    ...(process.env.PW_CHROMIUM_PATH ? { executablePath: process.env.PW_CHROMIUM_PATH } : {}),
  },
});

test.beforeAll(async () => {
  daemon = await startDaemon(port, `public_url = "${publicURL}"\n`);
});

test.afterAll(async () => {
  await daemon?.stop();
});

test("the UI and the terminal work at public_url", async ({ page }) => {
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));

  await page.goto(`${publicURL}/#token=${daemon.token}`);
  await expect(page.getByRole("button", { name: "Sign out" })).toBeVisible();

  await addRepo(page, daemon.repo);

  // The terminal's WebSocket passes the Origin check on the public host.
  await newWorkspace(page, "public-name", "hello from a VPN name");
  await page.getByRole("group", { name: "View" }).getByRole("button", { name: "Terminal" }).click();
  await expect(page.locator(".xterm-rows")).toContainText("task: hello from a VPN name");

  // Passkeys need https, so Sign-in and passkeys points to localhost.
  await settings(page, "Sign-in and passkeys");
  await expect(page.getByRole("link", { name: `http://localhost:${port}` })).toBeVisible();
  expect(errors).toEqual([]);
});

test("other host names are still refused", async ({ request }) => {
  const res = await request.get(`http://127.0.0.1:${port}/healthz`, { headers: { Host: `evil.test:${port}` } });
  expect(res.status()).toBe(403);
});
