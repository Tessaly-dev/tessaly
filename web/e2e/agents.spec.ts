// SPDX-License-Identifier: Apache-2.0
import { chmodSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { expect, test } from "@playwright/test";
import { startDaemon, type Daemon } from "./daemon";

let daemon: Daemon;
let bin: string;

// A fake "claude" on the daemon's PATH, so Settings offers it in one click.
// It prints its prompt, then echoes what you type.
test.beforeAll(async () => {
  bin = mkdtempSync(path.join(tmpdir(), "tess-e2e-bin-"));
  const claude = path.join(bin, "claude");
  writeFileSync(claude, '#!/bin/sh\necho "fake claude: $1"\nexec cat\n');
  chmodSync(claude, 0o755);
  daemon = await startDaemon(47_908, "", { PATH: `${bin}:${process.env.PATH ?? ""}` }, false);
});

test.afterAll(async () => {
  await daemon?.stop();
  rmSync(bin, { recursive: true, force: true });
});

test("set up agents in Settings and run one, with no config file or restart", async ({ page }) => {
  await page.goto(`${daemon.url}/#token=${daemon.token}`);
  await expect(page.getByRole("button", { name: "Sign out" })).toBeVisible();

  await page.getByRole("tab", { name: "Repositories" }).click();
  await page.getByLabel("Repository folder").fill(daemon.repo);
  await page.getByRole("button", { name: "Add repository" }).click();
  await expect(page.getByRole("listitem").filter({ hasText: daemon.repo })).toBeVisible();

  // A new install has no agents. The workspace sends you to Settings.
  await page.getByRole("tab", { name: "Home" }).click();
  await page.getByLabel("Workspace name").fill("First task");
  await page.getByRole("button", { name: "Create workspace" }).click();
  const detail = page.getByRole("region", { name: "Workspace" });
  await expect(detail.getByText("No agents set up yet.")).toBeVisible();
  await detail.getByRole("button", { name: "Set up an agent" }).click();
  await expect(page.getByRole("tab", { name: "Settings" })).toHaveAttribute("aria-selected", "true");

  // The installed CLI shows with where it was found. One click adds it.
  const settings = page.getByRole("tabpanel", { name: "Settings" });
  const found = settings.getByRole("list", { name: "Agent CLIs found on this machine" });
  await expect(found).toContainText(path.join(bin, "claude"));
  await found.getByRole("button", { name: "Add Claude Code" }).click();
  const agents = settings.getByRole("list", { name: "Agents" });
  await expect(agents).toContainText("claude {prompt}");
  await expect(found).toHaveCount(0);

  // A typo in the program shows at once and saves nothing.
  await settings.getByLabel("Name").fill("custom");
  await settings.getByLabel("Command, one argument per line").fill("no-such-agent-cli\n{prompt}");
  await settings.getByRole("button", { name: "Add agent" }).click();
  await expect(settings.getByRole("alert")).toContainText('cannot find the program "no-such-agent-cli"');

  // A custom agent, one argument per line. No shell reads the prompt.
  await settings
    .getByLabel("Command, one argument per line")
    .fill('sh\n-c\necho "custom: $1"; exec cat\ncustom-agent\n{prompt}');
  await settings.getByRole("button", { name: "Add agent" }).click();
  await expect(agents.getByRole("listitem").filter({ hasText: "custom" })).toBeVisible();

  // Both agents run straight away, with no restart.
  await page.getByRole("tab", { name: "Home" }).click();
  await detail.getByLabel("Agent").selectOption("claude");
  await detail.getByLabel("Prompt").fill("fix the login; rm -rf ~");
  await detail.getByRole("button", { name: "Start agent" }).click();
  await expect(page.locator(".xterm-rows")).toContainText("fake claude: fix the login; rm -rf ~");
  await detail.getByRole("button", { name: "Stop agent" }).click();
  await expect(detail.getByRole("button", { name: "Start agent" })).toBeVisible();

  // Edit the custom agent, then remove it.
  await page.getByRole("tab", { name: "Settings" }).click();
  await settings.getByRole("button", { name: "Edit custom" }).click();
  await expect(settings.getByLabel("Name")).toBeDisabled();
  await settings.getByLabel("Resume command, optional").fill("sh\n-c\necho resumed; exec cat");
  await settings.getByRole("button", { name: "Save changes" }).click();
  await expect(settings.getByRole("heading", { name: "Add an agent" })).toBeVisible();
  await settings.getByRole("button", { name: "Remove custom" }).click();
  await expect(agents.getByRole("listitem").filter({ hasText: "custom" })).toHaveCount(0);

  // Agents added in the UI stay after a restart.
  await daemon.restart();
  await page.goto(`${daemon.url}/#token=${daemon.token}`);
  await page.getByRole("tab", { name: "Settings" }).click();
  await expect(agents).toContainText("claude {prompt}");
});
