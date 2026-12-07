// SPDX-License-Identifier: Apache-2.0
import { readFileSync, writeFileSync } from "node:fs";
import path from "node:path";
import { expect, test, type Page } from "@playwright/test";
import { startDaemon, type Daemon } from "./daemon";
import { addRepo, newWorkspace } from "./ui";

let daemon: Daemon;

test.beforeAll(async () => {
  daemon = await startDaemon(27_912);
});

test.afterAll(async () => {
  await daemon?.stop();
});

// nudge types into the agent, so it prints and then goes quiet again. Going
// quiet ends a turn, which takes a checkpoint.
async function nudge(page: Page, text: string) {
  await page.getByRole("tab", { name: "Agent" }).click();
  await page.getByRole("group", { name: "View" }).getByRole("button", { name: "Terminal" }).click();
  await page.locator(".xterm").click();
  await page.keyboard.type(text);
  await page.keyboard.press("Enter");
  await expect(page.locator(".xterm-rows")).toContainText(text);
}

test("the activity tab lists events and restores a checkpoint", async ({ page }) => {
  test.setTimeout(90_000);
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));

  await page.goto(`${daemon.url}/#token=${daemon.token}`);
  await addRepo(page, daemon.repo);
  await newWorkspace(page, "roll-back", "write notes");
  const folder = (await page.getByRole("complementary", { name: "Details" }).locator("dd code").last().textContent()) ?? "";
  const notes = path.join(folder, "notes.txt");

  // Turn 1 writes "one", turn 2 writes "two". The agent here only echoes,
  // so the test plays its part and edits the file.
  writeFileSync(notes, "one\n");
  await nudge(page, "first turn");
  const activity = page.getByRole("region", { name: "Activity" });
  await page.getByRole("tab", { name: "Activity" }).click();
  await expect(activity).toContainText("Agent started");
  await expect(activity).toContainText("write notes");
  await expect(activity.getByRole("listitem").filter({ hasText: "1 file changed" }).first()).toBeVisible({ timeout: 20_000 });

  writeFileSync(notes, "two\n");
  await nudge(page, "second turn");
  await page.getByRole("tab", { name: "Activity" }).click();
  await expect(activity.getByRole("listitem").filter({ hasText: "1 file changed (+1 −1)" })).toBeVisible({ timeout: 20_000 });

  // Restore waits for the agent to stop.
  const firstTurn = activity.getByRole("listitem").filter({ hasText: "1 file changed (+1 −0)" });
  await expect(firstTurn.getByRole("button", { name: "Restore" })).toBeDisabled();
  await page.getByRole("button", { name: "Stop agent" }).click();
  await expect(page.locator(".chip")).not.toHaveText("Working");

  await firstTurn.getByRole("button", { name: "Restore" }).click();
  await page.getByRole("button", { name: "Restore files" }).click();
  await expect(activity.getByRole("status")).toContainText("holds the files from before");
  expect(readFileSync(notes, "utf8")).toBe("one\n");
  await expect(activity).toContainText("Checkpoint restored");

  await activity.getByRole("button", { name: "Undo restore" }).click();
  await expect.poll(() => readFileSync(notes, "utf8")).toBe("two\n");

  expect(errors).toEqual([]);
});
