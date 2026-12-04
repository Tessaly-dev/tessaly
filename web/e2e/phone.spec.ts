// SPDX-License-Identifier: Apache-2.0
import { expect, test } from "@playwright/test";
import { startDaemon, type Daemon } from "./daemon";
import { addRepo } from "./ui";

let daemon: Daemon;

test.beforeAll(async () => {
  daemon = await startDaemon(47_910);
});

test.afterAll(async () => {
  await daemon?.stop();
});

test.use({ viewport: { width: 390, height: 844 }, hasTouch: true });

test("on a phone, the menu sits at the bottom and you can reply to an agent", async ({ page }) => {
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));

  await page.goto(`${daemon.url}/#token=${daemon.token}`);
  await expect(page.getByRole("navigation", { name: "Main menu" }).getByRole("button", { name: /^Home/ })).toBeVisible();
  const box = await page.getByRole("complementary").boundingBox();
  expect(box && box.y + box.height).toBeGreaterThan(780);

  // Nothing scrolls sideways.
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);

  await addRepo(page, daemon.repo);
  await page.getByRole("complementary").getByRole("button", { name: "New workspace" }).click();
  await page.getByLabel("What should the agent do?").fill("Say hi");
  await page.getByRole("button", { name: "Create and start agent" }).click();
  await expect(page.getByLabel("Agent screen as text")).toContainText("task: Say hi");

  const message = page.getByLabel("Message to echo");
  await message.fill("hello from a phone");
  await page.getByRole("button", { name: "Send" }).tap();
  await expect(page.getByLabel("Agent screen as text")).toContainText("hello from a phone");
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);

  expect(errors).toEqual([]);
});
