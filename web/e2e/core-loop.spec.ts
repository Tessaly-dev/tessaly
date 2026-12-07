// SPDX-License-Identifier: Apache-2.0
import { expect, test, type Page } from "@playwright/test";
import { startDaemon, type Daemon } from "./daemon";
import { go, group } from "./ui";

let daemon: Daemon;

test.beforeAll(async () => {
  daemon = await startDaemon(27_901);
});

test.afterAll(async () => {
  await daemon?.stop();
});

// failOnPageErrors collects console errors and uncaught exceptions, which
// catches CSP violations and broken scripts. The browser also logs every 401,
// and those are expected while signed out, so they are left out.
function failOnPageErrors(page: Page): string[] {
  const errors: string[] = [];
  page.on("console", (m) => {
    if (m.type() === "error" && !m.text().includes("status of 401")) errors.push(m.text());
  });
  page.on("pageerror", (e) => errors.push(e.message));
  return errors;
}

test("sign in, run an agent from the home view, and use its terminal", async ({ page }) => {
  const errors = failOnPageErrors(page);

  // A wrong token is refused.
  await page.goto(daemon.url);
  await page.getByLabel("Token").fill("not-the-token");
  await page.getByRole("button", { name: "Sign in" }).click();
  await expect(page.getByRole("alert")).toHaveText("That token is not right.");

  // The link from "tess serve" signs in and clears the token from the URL.
  await page.goto(`${daemon.url}/#token=${daemon.token}`);
  await expect(page.getByRole("button", { name: "Sign out" })).toBeVisible();
  expect(page.url()).toBe(`${daemon.url}/`);

  // Browsers send the session cookie to every port on 127.0.0.1, so another
  // local server would get it. The cookie alone must not reach the API. The
  // session key from this origin's storage, added to the same cookie, does.
  const api = `${daemon.url}/api/v1/session`;
  expect((await page.request.get(api)).status()).toBe(401);
  const key = await page.evaluate(() => localStorage.getItem("tessaly.sessionKey"));
  expect(key).toBeTruthy();
  expect((await page.request.get(api, { headers: { "X-Tessaly-Key": key ?? "" } })).status()).toBe(200);

  // The session survives a reload.
  await page.reload();
  await expect(page.getByRole("button", { name: "Sign out" })).toBeVisible();

  // Before any workspace, Home shows the setup steps. The echo agent is set
  // up in config.toml, so the first step is done.
  await expect(page.getByRole("heading", { name: "Welcome to Tessaly" })).toBeVisible();
  await expect(page.getByText("1 of 3 done")).toBeVisible();
  await page.getByRole("button", { name: "Add a repository" }).click();
  await page.getByLabel("Repository folder").fill(daemon.repo);
  await page.getByRole("button", { name: "Add repository" }).click();
  await expect(page.getByRole("listitem").filter({ hasText: daemon.repo })).toContainText("demo-repo");

  // Create a workspace from a task. Its name comes from the task, and the
  // agent starts. The task reaches it as one argument, shell syntax and all.
  await go(page, "Home");
  await page.getByRole("button", { name: "New workspace" }).first().click();
  await page.getByLabel("What should the agent do?").fill("Fix login; rm -rf ~");
  await expect(page.getByText("tess/fix-login-rm-rf")).toBeVisible();
  await page.getByRole("button", { name: "Create and start agent" }).click();
  await expect(page.getByRole("heading", { level: 1, name: "Fix login rm rf" })).toBeVisible();
  // The screen shows as text first. Terminal gives full control.
  await expect(page.getByLabel("Agent screen as text")).toContainText("task: Fix login; rm -rf ~");
  await page.getByRole("group", { name: "View" }).getByRole("button", { name: "Terminal" }).click();
  const terminal = page.locator(".xterm-rows");
  await expect(terminal).toContainText("task: Fix login; rm -rf ~");

  // The echo agent now waits quietly for input, which the page says.
  await expect(page.getByText("echo is probably waiting for your reply")).toBeVisible({ timeout: 15_000 });

  // A message from the box reaches the agent, and its output comes back live.
  await page.getByLabel("Message to echo").fill("hello from the box");
  await page.getByLabel("Message to echo").press("Enter");
  await expect(terminal).toContainText("hello from the box");
  await page.getByRole("button", { name: "continue", exact: true }).click();
  await expect(terminal).toContainText("continue");

  // Typing straight into the terminal works too.
  await page.locator(".xterm").click();
  await page.keyboard.type("hello from the browser");
  await page.keyboard.press("Enter");
  await expect(terminal).toContainText("hello from the browser");

  // Home lists it under Waiting for your reply, with Reply as its action.
  await go(page, "Home");
  await expect(group(page, "Waiting for your reply")).toContainText("Fix login rm rf");
  await page.getByRole("button", { name: "Reply: fix-login-rm-rf" }).click();

  // Stop the agent. It moves to review, and the transcript stays visible.
  await page.getByRole("button", { name: "Stop agent" }).click();
  await expect(page.locator(".chip")).toHaveText("Ready to review");
  await expect(page.getByText("Last run exited with code -1.")).toBeVisible();
  await expect(terminal).toContainText("task: Fix login");
  await expect(page.getByLabel("What should the agent do next?")).toBeVisible();

  // The board shows the same workspace in its stage, and a click opens it.
  await go(page, "Home");
  await expect(group(page, "Ready to review")).toContainText("Stopped by you");
  await page.getByRole("button", { name: "Board" }).click();
  await expect(page.getByRole("region", { name: "Not started" })).not.toContainText("Fix login");
  await page.getByRole("region", { name: "Ready to review" }).getByRole("button", { name: /Fix login/ }).click();
  await expect(page.getByRole("heading", { level: 1, name: "Fix login rm rf" })).toBeVisible();

  // Archive the workspace. It leaves for Home, and shows as archived on the board.
  await page.getByRole("button", { name: "Archive fix-login-rm-rf" }).click();
  await expect(page.getByRole("heading", { level: 1, name: "All work" })).toBeVisible();
  await expect(page.getByRole("region", { name: "Archived" })).toContainText("Fix login rm rf");
  await page.getByRole("button", { name: "List" }).click();
  await expect(page.getByText("Nothing needs you.")).toBeVisible();

  // Sign out.
  await page.getByRole("button", { name: "Sign out" }).click();
  await expect(page.getByLabel("Token")).toBeVisible();
  expect(await page.evaluate(() => localStorage.getItem("tessaly.sessionKey"))).toBeNull();

  expect(errors).toEqual([]);
});
