// SPDX-License-Identifier: Apache-2.0
import { execFileSync } from "node:child_process";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { expect, test, type Page } from "@playwright/test";
import { startDaemon, type Daemon } from "./daemon";
import { addRepo, newWorkspace, settings } from "./ui";

// The chat agent is fakeacp. "write" makes it ask to edit a file, and "ask"
// makes it ask to run a command.
let daemon: Daemon;
let bin: string;

test.beforeAll(async () => {
  bin = mkdtempSync(path.join(tmpdir(), "tess-fakeacp-"));
  const fake = path.join(bin, "fakeacp");
  execFileSync("go", ["build", "-o", fake, "./internal/chat/fakeacp"], { cwd: path.resolve(import.meta.dirname, "../..") });
  daemon = await startDaemon(27_921, `[agents.helper]\ncommand = [${JSON.stringify(fake)}]\nchat = true\n\n`);
});

test.afterAll(async () => {
  await daemon?.stop();
  if (bin) rmSync(bin, { recursive: true, force: true });
});

async function say(page: Page, text: string) {
  const box = page.getByLabel("Message to helper");
  await box.fill(text);
  await box.press("Enter");
}

test("permission modes: a default in Settings, and a mode per workspace that answers for you", async ({ page }) => {
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.goto(`${daemon.url}/#token=${daemon.token}`);
  await addRepo(page, daemon.repo);

  // New workspaces start in the default from Settings.
  await settings(page, "Permissions");
  const def = page.getByLabel("New workspaces start in");
  await expect(def).toHaveValue("supervised");
  await def.selectOption({ label: "Auto-accept edits" });
  await expect(def).toHaveValue("auto-edit");
  await page.reload();
  await settings(page, "Permissions");
  await expect(page.getByLabel("New workspaces start in")).toHaveValue("auto-edit");

  // In auto-accept edits, an edit goes ahead without you.
  await newWorkspace(page, "edits", "write the notes", "helper");
  const mode = page.getByLabel("Permission mode");
  await expect(mode).toHaveValue("auto-edit");
  const log = page.getByRole("log", { name: "Conversation" });
  await expect(log).toContainText("I wrote the notes.");
  await expect(log).toContainText("Allowed by this workspace's permission mode: Allow once");

  // A command still waits for you.
  await say(page, "please ask first");
  const asks = page.getByRole("group", { name: "helper asks permission" });
  await expect(asks.last()).toContainText("npm test");
  await expect(asks.last().getByRole("button", { name: "Allow once" })).toBeVisible();
  await asks.last().getByRole("button", { name: "Allow once" }).click();
  await expect(asks.last()).toContainText("You chose: Allow once");

  // Full access answers commands too, from the next request on.
  await mode.selectOption({ label: "Full access" });
  await expect(mode).toHaveValue("full");
  await say(page, "ask once more");
  await expect(asks).toHaveCount(3);
  await expect(asks.last()).toContainText("Allowed by this workspace's permission mode");

  // The change shows in the activity log.
  await page.getByRole("tab", { name: "Activity" }).click();
  await expect(page.getByRole("region", { name: "Activity" })).toContainText("Permissions set to Full access");
  expect(errors).toEqual([]);
});
