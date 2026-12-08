// SPDX-License-Identifier: Apache-2.0
import { expect, type Page } from "@playwright/test";

// Helpers for the parts of the UI that most tests walk through.

// go opens a page from the main menu.
export async function go(page: Page, name: "Home" | "Repositories" | "Settings") {
  await page.getByRole("navigation", { name: "Main menu" }).getByRole("button", { name: new RegExp(`^${name}`) }).click();
}

// settings opens a section of Settings.
export async function settings(
  page: Page,
  section: "Agents" | "Extensions" | "Notifications" | "Permissions" | "Model prices" | "Sign-in and passkeys" | "Updates",
) {
  await go(page, "Settings");
  await page.getByRole("navigation", { name: "Settings sections" }).getByRole("button", { name: section }).click();
}

export async function addRepo(page: Page, path: string) {
  await go(page, "Repositories");
  await page.getByLabel("Repository folder").fill(path);
  await page.getByRole("button", { name: "Add repository" }).click();
  await expect(page.getByRole("listitem").filter({ hasText: path })).toBeVisible();
}

// newWorkspace creates a workspace named name. With a task it starts the
// agent too, with agent if given. It waits for the workspace page to open.
export async function newWorkspace(page: Page, name: string, task?: string, agent?: string) {
  await page.getByRole("complementary").getByRole("button", { name: "New workspace" }).click();
  if (agent) await page.getByRole("radio", { name: agent }).check();
  if (task) await page.getByLabel("What should the agent do?").fill(task);
  await page.getByText("More options").click();
  await page.getByLabel("Workspace name").fill(name);
  await page.getByRole("button", { name: task ? "Create and start agent" : "Create without starting" }).click();
  await expect(page.getByRole("navigation", { name: "Breadcrumb" })).toContainText(name);
}

// group is a section of the home list, such as "Ready to review".
export function group(page: Page, name: string) {
  return page.getByRole("region", { name: new RegExp(`^${name}`) });
}
