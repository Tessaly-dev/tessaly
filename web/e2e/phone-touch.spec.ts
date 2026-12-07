// SPDX-License-Identifier: Apache-2.0
import { expect, test, type Locator } from "@playwright/test";
import { startDaemon, type Daemon } from "./daemon";
import { addRepo } from "./ui";

let daemon: Daemon;

test.beforeAll(async () => {
  daemon = await startDaemon(27_930);
});

test.afterAll(async () => {
  await daemon?.stop();
});

test.use({ viewport: { width: 390, height: 844 }, hasTouch: true });

const fontSize = (l: Locator) => l.evaluate((e) => parseFloat(getComputedStyle(e).fontSize));
const height = async (l: Locator) => (await l.boundingBox())?.height ?? 0;

// iPhone Safari zooms in on a text box with text under 16px, and buttons
// under 44px are hard to hit with a thumb.
test("on a phone, text boxes do not zoom and buttons are big enough to tap", async ({ page }) => {
  await page.goto(`${daemon.url}/#token=${daemon.token}`);
  await addRepo(page, daemon.repo);
  expect(await fontSize(page.getByLabel("Repository folder"))).toBeGreaterThanOrEqual(16);

  await page.getByRole("complementary").getByRole("button", { name: "New workspace" }).click();
  const task = page.getByLabel("What should the agent do?");
  expect(await fontSize(task)).toBeGreaterThanOrEqual(16);
  await task.fill("Say hi");
  const start = page.getByRole("button", { name: "Create and start agent" });
  expect(await height(start)).toBeGreaterThanOrEqual(44);
  await start.click();
  await expect(page.getByLabel("Agent screen as text")).toContainText("task: Say hi");

  expect(await fontSize(page.getByLabel("Message to echo"))).toBeGreaterThanOrEqual(16);
  await page.keyboard.press("Control+k");
  expect(await fontSize(page.getByLabel("Search commands and workspaces"))).toBeGreaterThanOrEqual(16);
  await page.keyboard.press("Escape");
  for (const name of ["Send", "Stop agent", "Terminal", "continue"]) {
    expect(await height(page.getByRole("button", { name, exact: true })), name).toBeGreaterThanOrEqual(44);
  }
});
