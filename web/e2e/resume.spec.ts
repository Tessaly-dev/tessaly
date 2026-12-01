// SPDX-License-Identifier: Apache-2.0
import { expect, test } from "@playwright/test";
import { startDaemon, type Daemon } from "./daemon";
import { addRepo, group, newWorkspace } from "./ui";

let daemon: Daemon;

test.beforeAll(async () => {
  daemon = await startDaemon(47_902);
});

test.afterAll(async () => {
  await daemon?.stop();
});

test("resume an agent that a restart of tess cut off", async ({ page }) => {
  const errors: string[] = [];
  // A restart ends the session, so 401s and a dropped terminal are expected.
  page.on("pageerror", (e) => errors.push(e.message));

  await page.goto(`${daemon.url}/#token=${daemon.token}`);
  await addRepo(page, daemon.repo);
  await newWorkspace(page, "long-task", "keep going");
  await expect(page.getByLabel("Agent screen as text")).toContainText("task: keep going");

  // Restart tess. Nothing runs again until you press Resume.
  await daemon.restart();
  await page.goto(`${daemon.url}/#token=${daemon.token}`);
  const input = group(page, "Waiting for your reply");
  await expect(input).toContainText("Cut off when tess stopped");
  await expect(group(page, "Working")).toHaveCount(0);

  // Resume opens the workspace with the agent running again.
  await input.getByRole("button", { name: "Resume long-task" }).click();
  await expect(page.locator(".chip")).toHaveText("Working");
  await expect(page.getByLabel("Agent screen as text")).toContainText("resumed");

  expect(errors).toEqual([]);
});
