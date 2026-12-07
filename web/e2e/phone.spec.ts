// SPDX-License-Identifier: Apache-2.0
import { expect, test, type Page } from "@playwright/test";
import { startDaemon, type Daemon } from "./daemon";
import { addRepo, go, settings } from "./ui";

let daemon: Daemon;

test.beforeAll(async () => {
  daemon = await startDaemon(27_910);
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

// pageWidth is how wide the page is, which is wider than the screen when
// anything makes it scroll sideways.
const pageWidth = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth);

test("on a phone, nothing scrolls sideways once there is work", async ({ page }) => {
  await page.goto(`${daemon.url}/#token=${daemon.token}`);
  await addRepo(page, daemon.repo);
  await page.getByRole("complementary").getByRole("button", { name: "New workspace" }).click();
  await page.getByLabel("What should the agent do?").fill("Wide check");
  await page.getByRole("button", { name: "Create and start agent" }).click();
  await expect(page.getByLabel("Agent screen as text")).toContainText("task: Wide check");

  // The bottom menu keeps its four buttons on screen, without the
  // workspace list that the sidebar shows on a computer.
  const menu = page.getByRole("complementary");
  await expect(menu.getByRole("navigation", { name: "Workspaces" })).toBeHidden();
  for (const name of [/^Home/, /^New workspace/, /^Repositories/, /^Settings/]) {
    await expect(menu.getByRole("button", { name })).toBeInViewport({ ratio: 1 });
  }

  await go(page, "Home");
  await expect(page.getByRole("group", { name: "View" }).getByRole("button", { name: /Board/ })).toBeInViewport({ ratio: 1 });
  expect(await pageWidth(page)).toBeLessThanOrEqual(390);

  // The board's columns scroll in their own box.
  await page.getByRole("group", { name: "View" }).getByRole("button", { name: /Board/ }).click();
  await expect(page.getByRole("region", { name: "Working" })).toBeVisible();
  expect(await pageWidth(page)).toBeLessThanOrEqual(390);

  // So does the model prices table.
  await settings(page, "Model prices");
  await expect(page.getByRole("table", { name: "Model prices" })).toBeVisible();
  expect(await pageWidth(page)).toBeLessThanOrEqual(390);
});
