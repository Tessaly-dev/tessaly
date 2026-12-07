// SPDX-License-Identifier: Apache-2.0
import { execFileSync } from "node:child_process";
import { existsSync, mkdtempSync, readdirSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { expect, test } from "@playwright/test";
import { startDaemon, type Daemon } from "./daemon";
import { addRepo } from "./ui";

let daemon: Daemon;
let scratch: string;
let head: string;
const savedPath = process.env.PATH;

function git(dir: string, ...args: string[]) {
  return execFileSync("git", ["-C", dir, "-c", "user.name=T", "-c", "user.email=t@example.com", ...args])
    .toString()
    .trim();
}

// The repo's origin is a local bare repo with pull request ref 3, as GitHub
// keeps one. git reaches it through the ext:: transport, so Tessaly asks the
// stand-in gh on PATH about it, and the test needs no GitHub account.
test.beforeAll(async () => {
  scratch = mkdtempSync(path.join(tmpdir(), "tess-e2e-pr-"));
  // The daemon finds gh on its PATH, so set it first. gh is written below.
  process.env.PATH = `${scratch}${path.delimiter}${savedPath}`;
  daemon = await startDaemon(47_918);

  git(daemon.repo, "switch", "-q", "-c", "feature");
  writeFileSync(path.join(daemon.repo, "FEATURE"), "");
  git(daemon.repo, "add", "FEATURE");
  git(daemon.repo, "commit", "-q", "-m", "feature");
  head = git(daemon.repo, "rev-parse", "HEAD");
  git(daemon.repo, "switch", "-q", "-");
  const bare = path.join(scratch, "origin.git");
  execFileSync("git", ["clone", "-q", "--bare", daemon.repo, bare]);
  git(bare, "update-ref", "refs/pull/3/head", head);
  git(daemon.repo, "branch", "-q", "-D", "feature");
  git(daemon.repo, "remote", "add", "origin", `ext::git %s ${bare}`);
  git(daemon.repo, "config", "protocol.ext.allow", "always");

  const pr = `{"number":3,"title":"Add the feature","url":"https://github.com/acme/demo/pull/3","state":"OPEN","headRefName":"feature","headRefOid":"${head}","isCrossRepository":false}`;
  writeFileSync(
    path.join(scratch, "gh"),
    ["#!/bin/sh", `if [ "$2" = list ]; then echo '[${pr}]'; exit 0; fi`, `if [ "$2" = view ]; then echo '${pr}'; exit 0; fi`, "exit 0", ""].join("\n"),
    { mode: 0o700 },
  );
});

test.afterAll(async () => {
  process.env.PATH = savedPath;
  await daemon?.stop();
  rmSync(scratch, { recursive: true, force: true });
});

test("start a workspace from an open pull request", async ({ page }) => {
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.goto(`${daemon.url}/#token=${daemon.token}`);
  await addRepo(page, daemon.repo);
  await page.getByRole("complementary").getByRole("button", { name: "New workspace" }).click();
  await page.getByText("More options").click();
  await page.getByRole("button", { name: "Start from a pull request" }).click();
  await page.getByRole("group", { name: "Open pull requests" }).getByRole("button", { name: /#3 Add the feature/ }).click();

  await expect(page.getByRole("link", { name: "#3" })).toHaveAttribute("href", "https://github.com/acme/demo/pull/3");
  await expect(page.getByText("so the same pull request updates")).toBeVisible();
  await expect(page.getByLabel("Workspace name")).toHaveValue("pr-3-add-the-feature");
  await page.getByRole("button", { name: "Create without starting" }).click();
  await expect(page.getByRole("navigation", { name: "Breadcrumb" })).toContainText("pr-3-add-the-feature");

  // The worktree starts from the pull request's head.
  const root = path.join(daemon.home, "worktrees");
  const [repoDir] = readdirSync(root);
  const worktree = path.join(root, repoDir, "pr-3-add-the-feature");
  expect(existsSync(path.join(worktree, "FEATURE"))).toBe(true);
  expect(git(worktree, "rev-parse", "HEAD")).toBe(head);
  expect(errors).toEqual([]);
});
