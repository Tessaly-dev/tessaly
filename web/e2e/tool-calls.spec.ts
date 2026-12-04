// SPDX-License-Identifier: Apache-2.0
import { rmSync } from "node:fs";
import { expect, test } from "@playwright/test";
import { startDaemon, type Daemon } from "./daemon";
import { fakeClaudeBin } from "./fakeClaude";
import { addRepo, newWorkspace } from "./ui";

let daemon: Daemon;
let bin: string;


test.beforeAll(async () => {
  bin = fakeClaudeBin();
  daemon = await startDaemon(
    47_913,
    `[agents.claude]\ncommand = ["claude", "{prompt}"]\n`,
    { PATH: `${bin}:${process.env.PATH ?? ""}` },
    false,
  );
});

test.afterAll(async () => {
  await daemon?.stop();
  rmSync(bin, { recursive: true, force: true });
});

test("tool calls from Claude Code hooks show on the activity tab", async ({ page }) => {
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));

  await page.goto(`${daemon.url}/#token=${daemon.token}`);
  await addRepo(page, daemon.repo);
  await newWorkspace(page, "hooked", "fix the login");
  await expect(page.getByLabel("Agent screen as text")).toContainText("task: fix the login");

  await page.getByRole("tab", { name: "Activity" }).click();
  const activity = page.getByRole("region", { name: "Activity" });
  await expect(activity).toContainText("Ran go test ./...");
  await expect(activity).toContainText("Edited login.go");
  await expect(activity).toContainText("claude finished its turn, 12.5k tokens");

  expect(errors).toEqual([]);
});
