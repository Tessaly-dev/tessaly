// SPDX-License-Identifier: Apache-2.0
import { expect, test } from "@playwright/test";
import { startDaemon, type Daemon } from "./daemon";
import { addRepo } from "./ui";

let daemon: Daemon;

test.beforeAll(async () => {
  daemon = await startDaemon(47_931);
});

test.afterAll(async () => {
  await daemon?.stop();
});

// A short phone, so the message box would sit below the fold.
test.use({ viewport: { width: 375, height: 640 }, hasTouch: true });

test("on a phone, the workspace header is one short bar and the message box stays above the menu", async ({ page }) => {
  await page.goto(`${daemon.url}/#token=${daemon.token}`);
  await addRepo(page, daemon.repo);
  await page.getByRole("complementary").getByRole("button", { name: "New workspace" }).click();
  await page.getByLabel("What should the agent do?").fill("Say hi");
  await page.getByRole("button", { name: "Create and start agent" }).click();
  await expect(page.getByLabel("Agent screen as text")).toContainText("task: Say hi");

  // Home, the status and Stop agent share one bar. The title names the
  // workspace, so the breadcrumb does not repeat it.
  const crumbs = page.getByRole("navigation", { name: "Breadcrumb" });
  await expect(crumbs.getByRole("button", { name: "Home" })).toBeVisible();
  await expect(crumbs.getByText("demo-repo")).toBeHidden();
  const head = await page.locator(".workspace > .page-head").boundingBox();
  expect(head?.height).toBeLessThan(64);
  await expect(page.getByRole("button", { name: "Stop agent" })).toBeInViewport({ ratio: 1 });

  // The message box and Send show above the bottom menu without scrolling.
  const menu = page.getByRole("complementary").filter({ has: page.getByRole("navigation", { name: "Main menu" }) });
  const menuTop = (await menu.boundingBox())?.y ?? 0;
  const message = page.getByLabel("Message to echo");
  const box = await message.boundingBox();
  expect(box && box.y + box.height).toBeLessThanOrEqual(menuTop);
  await expect(page.getByRole("button", { name: "Send" })).toBeInViewport({ ratio: 1 });

  await message.fill("still here");
  await page.getByRole("button", { name: "Send" }).tap();
  await expect(page.getByLabel("Agent screen as text")).toContainText("still here");
});
