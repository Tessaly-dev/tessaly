// SPDX-License-Identifier: Apache-2.0
import path from "node:path";
import { expect, test } from "@playwright/test";
import { startDaemon, type Daemon } from "./daemon";
import { addRepo } from "./ui";

let daemon: Daemon;

test.beforeAll(async () => {
  daemon = await startDaemon(27_934);
});

test.afterAll(async () => {
  await daemon?.stop();
});

test("a prompt link drafts a task, and nothing starts until you press the button", async ({ page }) => {
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.goto(`${daemon.url}/#token=${daemon.token}`);
  await addRepo(page, daemon.repo);
  const repo = path.basename(daemon.repo);

  // A link with markup in it shows as plain text.
  const task = "Fix the login loop.\n<img src=x onerror=alert(1)>";
  const link = `${daemon.url}/?${new URLSearchParams({ task, repo, agent: "echo" })}`;
  await page.goto(link);
  await expect(page.getByRole("heading", { level: 1, name: "New workspace" })).toBeVisible();
  await expect(page.getByRole("note")).toContainText("This task came from a link");
  await expect(page.getByLabel("What should the agent do?")).toHaveValue(task);
  await expect(page.getByRole("radio", { name: "echo" })).toBeChecked();
  expect(new URL(page.url()).search).toBe("");

  // Opening the link made no workspace.
  const key = await page.evaluate(() => localStorage.getItem("tessaly.sessionKey"));
  const list = await page.request.get(`${daemon.url}/api/v1/workspaces`, { headers: { "X-Tessaly-Key": key ?? "" } });
  expect(list.ok()).toBe(true);
  expect(await list.json()).toEqual([]);

  await page.getByText("More options").click();
  await page.getByLabel("Workspace name").fill("from-link");
  await page.getByRole("button", { name: "Create and start agent" }).click();
  await expect(page.getByRole("navigation", { name: "Breadcrumb" })).toContainText("from-link");
  expect(errors).toEqual([]);
});
