// SPDX-License-Identifier: Apache-2.0
import { createServer, type Server } from "node:http";
import type { AddressInfo } from "node:net";
import { expect, test } from "@playwright/test";
import { startDaemon, type Daemon } from "./daemon";

let daemon: Daemon;
let releases: Server;
let requests = 0;

// A fake GitHub release list. v999.1.0 is beta, so stable users get v999.0.2.
// The release candidate and the draft never show.
const list = JSON.stringify([
  { tag_name: "v999.2.0-rc.1", draft: false },
  { tag_name: "v999.3.0", draft: true },
  { tag_name: "v999.1.0", draft: false },
  { tag_name: "v999.0.2", draft: false },
  { tag_name: "v999.0.1", draft: false },
]);

test.beforeAll(async () => {
  releases = createServer((req, res) => {
    requests++;
    if (!req.url?.startsWith("/releases")) {
      res.statusCode = 404;
      res.end();
      return;
    }
    res.setHeader("Content-Type", "application/json");
    res.end(list);
  });
  await new Promise<void>((resolve) => releases.listen(0, "127.0.0.1", resolve));
  const { port } = releases.address() as AddressInfo;
  daemon = await startDaemon(47_907, "", { TESSALY_UPDATE_URL: `http://127.0.0.1:${port}` });
});

test.afterAll(async () => {
  await daemon?.stop();
  releases?.close();
});

test("shows a new version, links to the changelog, and turns off", async ({ page }) => {
  const health = (await (await fetch(`${daemon.url}/healthz`)).json()) as { version: string };
  expect(health.version, 'build bin/tess with a release version: run "make e2e"').toMatch(/^v\d+\.\d+\.\d+/);

  // The daemon checks as it starts. The UI asks for the answer once per
  // load, so reload until the check is done.
  await page.goto(`${daemon.url}/#token=${daemon.token}`);
  await expect(page.getByRole("button", { name: "Sign out" })).toBeVisible();
  await expect(async () => {
    await page.reload();
    await expect(page.getByText("is available")).toBeVisible({ timeout: 1_000 });
  }).toPass();
  const notice = page.getByRole("status").filter({ hasText: "is available" });
  await expect(notice).toContainText(`Tessaly v999.0.2 is available. You run ${health.version}.`);
  const link = notice.getByRole("link", { name: "See what changed" });
  await expect(link).toHaveAttribute("href", "https://tessaly.dev/changelog/#v999.0.2");
  await expect(link).toHaveAttribute("target", "_blank");

  // The notice blocks nothing: the tabs still work under it.
  await page.getByRole("tab", { name: "Repositories" }).click();
  await expect(page.getByLabel("Repository folder")).toBeVisible();

  // Dismiss hides it for this version, across reloads.
  await notice.getByRole("button", { name: "Dismiss" }).click();
  await expect(notice).toHaveCount(0);
  await page.reload();
  await expect(page.getByRole("button", { name: "Sign out" })).toBeVisible();
  await expect(page.getByText("is available")).toHaveCount(0);

  // Turning checks off is saved in the daemon and survives a restart.
  await page.evaluate(() => window.localStorage.removeItem("tessaly.updateDismissed"));
  await page.reload();
  await expect(page.getByText("is available")).toBeVisible();
  await page.getByRole("tab", { name: "Settings" }).click();
  const box = page.getByRole("checkbox", { name: "Tell me when a new version is out" });
  await expect(box).toBeChecked();
  await box.uncheck();
  await expect(page.getByText("is available")).toHaveCount(0);

  // A restart ends the session, so sign in again.
  await daemon.restart();
  const before = requests;
  await page.goto(`${daemon.url}/#token=${daemon.token}`);
  await expect(page.getByRole("button", { name: "Sign out" })).toBeVisible();
  await page.getByRole("tab", { name: "Settings" }).click();
  await expect(box).not.toBeChecked();
  await expect(page.getByText("is available")).toHaveCount(0);
  expect(requests, "a daemon with checks off asks for no releases").toBe(before);

  // Turning it back on checks straight away.
  await box.check();
  await expect.poll(() => requests).toBeGreaterThan(before);
  await expect(async () => {
    await page.reload();
    await expect(page.getByText("is available")).toBeVisible({ timeout: 1_000 });
  }).toPass();
});
