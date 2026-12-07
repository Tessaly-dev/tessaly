// SPDX-License-Identifier: Apache-2.0
import { expect, test } from "@playwright/test";
import { startDaemon, type Daemon } from "./daemon";
import { addRepo, newWorkspace } from "./ui";

let daemon: Daemon;

test.beforeAll(async () => {
  daemon = await startDaemon(27_911);
});

test.afterAll(async () => {
  await daemon?.stop();
});

test("the command bar and keyboard shortcuts move around the app", async ({ page }) => {
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));

  await page.goto(`${daemon.url}/#token=${daemon.token}`);
  await addRepo(page, daemon.repo);
  await newWorkspace(page, "fix-login", "Say hi");
  await expect(page.getByLabel("Agent screen as text")).toContainText("task: Say hi");

  // Ctrl+K in the terminal belongs to the agent.
  await page.getByRole("group", { name: "View" }).getByRole("button", { name: "Terminal" }).click();
  await page.getByLabel("Agent terminal").click();
  await page.keyboard.press("Control+k");
  await expect(page.getByRole("dialog")).toHaveCount(0);

  // G then H goes home, once focus leaves the terminal.
  await page.getByRole("heading", { level: 1, name: "Fix login" }).click();
  await page.keyboard.press("g");
  await page.keyboard.press("h");
  await expect(page.getByRole("heading", { level: 1, name: "Needs you" })).toBeVisible();

  // The command bar finds the workspace by name.
  await page.keyboard.press("Control+k");
  const bar = page.getByRole("dialog", { name: "Command bar" });
  await expect(bar.getByRole("combobox")).toBeFocused();
  await page.keyboard.type("fix log");
  await expect(bar.getByRole("option")).toHaveCount(1);
  await page.keyboard.press("Enter");
  await expect(bar).toHaveCount(0);
  await expect(page.getByRole("heading", { level: 1, name: "Fix login" })).toBeVisible();

  // The search button opens it too, and Escape closes it.
  await page.getByRole("button", { name: /Search or jump to/ }).click();
  await page.keyboard.type("repositories");
  await page.keyboard.press("Enter");
  await expect(page.getByRole("heading", { level: 1, name: "Repositories" })).toBeVisible();
  await page.keyboard.press("/");
  await page.keyboard.press("Escape");
  await expect(page.getByRole("dialog")).toHaveCount(0);

  // ? lists the shortcuts.
  await page.keyboard.press("?");
  const keys = page.getByRole("dialog", { name: "Keyboard shortcuts" });
  await expect(keys).toContainText("Go to Home");
  await page.keyboard.press("Escape");
  await expect(keys).toHaveCount(0);

  // C starts a new workspace, but not while you type in a field.
  await page.keyboard.press("c");
  await expect(page.getByRole("heading", { level: 1, name: "New workspace" })).toBeVisible();
  await page.getByLabel("What should the agent do?").fill("g");
  await page.keyboard.press("h");
  await expect(page.getByLabel("What should the agent do?")).toHaveValue("gh");

  expect(errors).toEqual([]);
});
