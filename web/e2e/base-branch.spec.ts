// SPDX-License-Identifier: Apache-2.0
import { execFileSync } from "node:child_process";
import { existsSync, readdirSync } from "node:fs";
import path from "node:path";
import { expect, test } from "@playwright/test";
import { startDaemon, type Daemon } from "./daemon";
import { addRepo } from "./ui";

let daemon: Daemon;

test.beforeAll(async () => {
  daemon = await startDaemon(27_917);
});

test.afterAll(async () => {
  await daemon?.stop();
});

function git(...args: string[]) {
  execFileSync("git", ["-C", daemon.repo, "-c", "user.name=T", "-c", "user.email=t@example.com", ...args]);
}

test("start a workspace from another branch", async ({ page }) => {
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));
  // A release branch with a file the current branch does not have.
  git("switch", "-q", "-c", "release");
  git("commit", "-q", "--allow-empty", "-m", "release");
  execFileSync("touch", [path.join(daemon.repo, "RELEASE")]);
  git("add", "RELEASE");
  git("commit", "-q", "-m", "release file");
  git("switch", "-q", "-");

  await page.goto(`${daemon.url}/#token=${daemon.token}`);
  await addRepo(page, daemon.repo);
  await page.getByRole("complementary").getByRole("button", { name: "New workspace" }).click();
  await page.getByText("More options").click();
  const base = page.getByLabel("Base branch");
  await expect(base.getByRole("option", { name: "release" })).toBeAttached();
  await expect(base).toHaveValue("");
  await base.selectOption("release");
  await expect(page.locator("summary")).toContainText("from release");
  await page.getByLabel("Workspace name").fill("hotfix");
  await page.getByRole("button", { name: "Create without starting" }).click();
  await expect(page.getByRole("navigation", { name: "Breadcrumb" })).toContainText("hotfix");

  // The worktree starts from release, so it has release's file.
  const root = path.join(daemon.home, "worktrees");
  const [repoDir] = readdirSync(root);
  expect(existsSync(path.join(root, repoDir, "hotfix", "RELEASE"))).toBe(true);
  expect(errors).toEqual([]);
});
