// SPDX-License-Identifier: Apache-2.0
import { execFileSync } from "node:child_process";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { expect, test, type Page } from "@playwright/test";
import { startDaemon, type Daemon } from "./daemon";
import { addRepo, newWorkspace } from "./ui";

// The chat agent is fakeacp, a scripted ACP agent that needs no model or
// keys. Words in each message pick what it does: ask, edit, slow, crash.
let daemon: Daemon;
let bin: string;

test.beforeAll(async () => {
  bin = mkdtempSync(path.join(tmpdir(), "tess-fakeacp-"));
  const fake = path.join(bin, "fakeacp");
  execFileSync("go", ["build", "-o", fake, "./internal/chat/fakeacp"], { cwd: path.resolve(import.meta.dirname, "../..") });
  daemon = await startDaemon(27_913, `[agents.helper]\ncommand = [${JSON.stringify(fake)}]\nchat = true\n\n`);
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

test("chat with an ACP agent: replies, permission, diffs, model, stop and history", async ({ page }) => {
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.goto(`${daemon.url}/#token=${daemon.token}`);
  await addRepo(page, daemon.repo);
  await newWorkspace(page, "chatty", "hello there", "helper");

  const log = page.getByRole("log", { name: "Conversation" });
  await expect(log).toContainText("You said: hello there");
  await expect(log.getByText("Thinking", { exact: true })).toBeVisible();
  // A chat agent shows no Chat/Terminal switch.
  await expect(page.getByRole("group", { name: "View" })).toHaveCount(0);

  // A permission request waits for you, and the run's output shows as text.
  await say(page, "please ask first");
  const ask = page.getByRole("group", { name: "helper asks permission" });
  await expect(ask).toContainText("npm test");
  await ask.getByRole("button", { name: "Allow once" }).click();
  await expect(ask).toContainText("You chose: Allow once");
  await expect(log).toContainText("All 12 tests pass.");

  // An edit shows its diff.
  await say(page, "edit the login");
  await expect(log).toContainText("+res.clearCookie(sid)");
  await expect(log.locator("strong", { hasText: "cookie" })).toBeVisible();

  // HTML from the agent stays text.
  await say(page, '<img src=x onerror="window.pwned=1"> <a href="javascript:alert(1)">x</a>');
  await expect(log).toContainText('You said: <img src=x onerror="window.pwned=1">');
  await expect(log.locator("img")).toHaveCount(0);
  await expect(log.locator("a")).toHaveCount(0);
  expect(await page.evaluate(() => (window as unknown as { pwned?: number }).pwned)).toBeUndefined();

  // The model picker switches the agent's model.
  const model = page.getByRole("combobox", { name: "Model" });
  await model.selectOption("large");
  await expect(model).toHaveValue("large");

  // Typing a slash offers the agent's commands. Tab picks one.
  const box = page.getByLabel("Message to helper");
  await box.fill("/te");
  const commands = page.getByRole("listbox", { name: "Commands" });
  await expect(commands.getByRole("option")).toHaveText(["/test test name or pathRun the tests"]);
  await box.press("Tab");
  await expect(box).toHaveValue("/test ");
  await expect(commands).toHaveCount(0);
  await box.fill("");

  // Stop turn ends a long turn.
  await say(page, "go slow");
  await page.getByRole("button", { name: "Stop turn" }).click();
  await expect(log).toContainText("You stopped this turn.");
  await expect(page.getByRole("button", { name: "Send" })).toBeVisible();

  // Once the agent stops, the chat stays readable, also after a reload.
  await say(page, "crash now");
  await expect(page.getByLabel("Message to helper")).toHaveCount(0);
  await page.reload();
  await page.getByRole("navigation", { name: "Workspaces" }).getByRole("button", { name: "chatty" }).click();
  await expect(page.getByRole("log", { name: "Conversation" })).toContainText("You said: hello there");

  expect(errors).toEqual([]);
});

test("a terminal agent shows its screen as text, and switches to the terminal", async ({ page }) => {
  await page.goto(`${daemon.url}/#token=${daemon.token}`);
  await addRepo(page, daemon.repo);
  await newWorkspace(page, "screen-view", "print me", "echo");

  const view = page.getByRole("group", { name: "View" });
  await expect(view.getByRole("button", { name: "Chat" })).toHaveAttribute("aria-pressed", "true");
  await expect(page.getByLabel("Agent screen as text")).toContainText("task: print me");

  await view.getByRole("button", { name: "Terminal" }).click();
  await expect(page.locator(".xterm-rows")).toContainText("task: print me");

  // The choice is remembered.
  await page.reload();
  await page.getByRole("navigation", { name: "Workspaces" }).getByRole("button", { name: "screen-view" }).click();
  await expect(page.getByRole("group", { name: "View" }).getByRole("button", { name: "Terminal" })).toHaveAttribute(
    "aria-pressed",
    "true",
  );
});
