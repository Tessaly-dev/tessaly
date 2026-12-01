// SPDX-License-Identifier: Apache-2.0
import { expect, test } from "@playwright/test";
import { startDaemon, type Daemon } from "./daemon";
import { addRepo, newWorkspace } from "./ui";

let daemon: Daemon;

test.beforeAll(async () => {
  daemon = await startDaemon(47_912);
});

test.afterAll(async () => {
  await daemon?.stop();
});

test("the activity tab lists what happened in a workspace", async ({ page }) => {
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));

  await page.goto(`${daemon.url}/#token=${daemon.token}`);
  await addRepo(page, daemon.repo);
  await newWorkspace(page, "timeline", "write notes");
  await expect(page.getByLabel("Agent screen as text")).toContainText("task: write notes");

  await page.getByRole("tab", { name: "Activity" }).click();
  const activity = page.getByRole("region", { name: "Activity" });
  await expect(activity).toContainText("Workspace created");
  await expect(activity).toContainText("Agent started");
  await expect(activity).toContainText("write notes");

  // The agent goes quiet after 5 seconds, and the tab picks that up.
  await expect(activity).toContainText("Waiting for you", { timeout: 15_000 });

  await page.getByRole("button", { name: "Stop agent" }).click();
  await expect(activity).toContainText("You stopped echo");
  await expect(activity.getByRole("listitem").first()).toContainText("Agent stopped");

  expect(errors).toEqual([]);
});
