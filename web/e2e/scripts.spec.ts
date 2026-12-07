// SPDX-License-Identifier: Apache-2.0
import { writeFileSync } from "node:fs";
import path from "node:path";
import { expect, test } from "@playwright/test";
import { startDaemon, type Daemon } from "./daemon";
import { addRepo, newWorkspace } from "./ui";

let daemon: Daemon;

test.beforeAll(async () => {
  daemon = await startDaemon(47_933);
});

test.afterAll(async () => {
  await daemon?.stop();
});

test("add scripts, run setup before the agent, and trust a changed file again", async ({ page }) => {
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));

  await page.goto(`${daemon.url}/#token=${daemon.token}`);
  await addRepo(page, daemon.repo);

  // Add scripts from the UI. Saving them trusts them, since you wrote them.
  await newWorkspace(page, "first");
  await page.getByRole("tab", { name: "Scripts" }).click();
  await page.getByRole("button", { name: "Add scripts" }).click();
  await page.getByLabel(/^Setup/).fill('sleep 1; echo "setup for $TESSALY_WORKSPACE"; touch installed');
  await page.getByLabel(/^Test/).fill("echo tests-pass");
  await page.getByRole("button", { name: "Save scripts" }).click();
  await expect(page.getByRole("button", { name: "Run dev" })).toHaveCount(0);

  await page.getByRole("button", { name: "Run test" }).click();
  await expect(page.getByText("Test exited with code 0.")).toBeVisible();
  await expect(page.getByLabel("Script output")).toContainText("tests-pass");

  // A new workspace runs setup first. The agent starts once it ends.
  await page.getByRole("complementary").getByRole("button", { name: "New workspace" }).click();
  await page.getByLabel("What should the agent do?").fill("check installed");
  await page.getByText("More options").click();
  await page.getByLabel("Workspace name").fill("second");
  await page.getByRole("button", { name: "Create and start agent" }).click();
  await expect(page.getByText("echo starts when it ends")).toBeVisible();
  await expect(page.getByLabel("Agent screen as text")).toContainText("task: check installed", { timeout: 15_000 });
  await page.getByRole("tab", { name: "Scripts" }).click();
  await expect(page.getByText("Setup exited with code 0.")).toBeVisible();
  await expect(page.getByLabel("Script output")).toContainText("setup for second");

  // A change to the file, such as from a pull, needs your trust again.
  writeFileSync(path.join(daemon.repo, ".tessaly", "scripts.toml"), 'test = "echo changed"\n');
  await page.getByRole("tab", { name: "Activity" }).click();
  await page.getByRole("tab", { name: "Scripts" }).click();
  await expect(page.getByText("Review these scripts before Tessaly runs them.", { exact: false })).toBeVisible();
  await expect(page.locator(".scripts-file")).toHaveText('test = "echo changed"\n');
  await expect(page.getByRole("button", { name: "Run test" })).toHaveCount(0);
  await page.getByRole("button", { name: "Trust these scripts" }).click();
  await page.getByRole("button", { name: "Run test" }).click();
  await expect(page.getByLabel("Script output")).toContainText("changed");

  expect(errors).toEqual([]);
});
