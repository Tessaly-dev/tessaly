// SPDX-License-Identifier: Apache-2.0
import { expect, test } from "@playwright/test";
import { startDaemon, type Daemon } from "./daemon";
import { go } from "./ui";

let daemon: Daemon;

test.beforeAll(async () => {
  daemon = await startDaemon(27_932);
});

test.afterAll(async () => {
  await daemon?.stop();
});

test.use({ viewport: { width: 375, height: 760 }, hasTouch: true });

test("on a phone, settings sections sit in one row you swipe", async ({ page }) => {
  await page.goto(`${daemon.url}/#token=${daemon.token}`);
  await go(page, "Settings");
  const sections = page.getByRole("navigation", { name: "Settings sections" }).getByRole("button");
  // No fixed count, so a new section does not break this test.
  await expect(sections.getByText("Updates")).toBeVisible();
  const tops = await sections.evaluateAll((els) => els.map((e) => Math.round(e.getBoundingClientRect().top)));
  expect(new Set(tops).size).toBe(1);
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(375);

  // The last section is still reachable.
  await sections.last().click();
  await expect(page.getByRole("heading", { name: "Updates" })).toBeVisible();
});

test("on a touch screen, the command bar hides its keyboard hints", async ({ page }) => {
  await page.goto(`${daemon.url}/#token=${daemon.token}`);
  const bar = page.getByRole("dialog", { name: "Command bar" });
  // The shortcut works once the app has loaded, so try until it opens.
  await expect(async () => {
    await page.keyboard.press("Control+k");
    await expect(bar).toBeVisible({ timeout: 1_000 });
  }).toPass();
  await expect(bar.getByRole("option", { name: /New workspace/ })).toBeVisible();
  await expect(bar.locator("kbd").first()).toBeHidden();
  await expect(bar.getByText("to move")).toBeHidden();
});
