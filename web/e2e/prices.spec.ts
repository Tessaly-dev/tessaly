// SPDX-License-Identifier: Apache-2.0
import { rmSync } from "node:fs";
import { expect, test } from "@playwright/test";
import { startDaemon, type Daemon } from "./daemon";
import { fakeClaudeBin } from "./fakeClaude";
import { addRepo, newWorkspace, settings } from "./ui";

let daemon: Daemon;
let bin: string;

test.beforeAll(async () => {
  bin = fakeClaudeBin();
  daemon = await startDaemon(
    27_914,
    `[agents.claude]\ncommand = ["claude", "{prompt}"]\n`,
    { PATH: `${bin}:${process.env.PATH ?? ""}` },
    false,
  );
});

test.afterAll(async () => {
  await daemon?.stop();
  rmSync(bin, { recursive: true, force: true });
});

test("a price set in Settings gives each turn a dollar estimate", async ({ page }) => {
  const errors: string[] = [];
  page.on("pageerror", (e) => errors.push(e.message));

  await page.goto(`${daemon.url}/#token=${daemon.token}`);
  await settings(page, "Model prices");
  const prices = page.getByRole("table", { name: "Model prices" });
  await expect(prices).toContainText("claude-opus-5-5");

  // The fake agent reports a model with no built-in price, so add one.
  await page.getByLabel("Model name").fill("claude-x");
  await page.getByLabel("Input, dollars per million tokens").fill("10");
  await page.getByLabel("Output, dollars per million tokens").fill("10");
  await page.getByLabel("Cache read, dollars per million tokens").fill("1");
  await page.getByLabel("Cache write, dollars per million tokens").fill("10");
  await page.getByRole("button", { name: "Add price" }).click();
  await expect(page.getByLabel("Output price for claude-x")).toHaveValue("10");

  // A built-in price can change and go back.
  await page.getByLabel("Output price for claude-opus-5-5").fill("18");
  await page.getByRole("button", { name: "Save claude-opus-5-5" }).click();
  await page.getByRole("button", { name: "Reset claude-opus-5-5" }).click();
  await expect(page.getByLabel("Output price for claude-opus-5-5")).toHaveValue("20");

  // 1,200 input, 300 output and 11,000 cache read tokens at these prices.
  await addRepo(page, daemon.repo);
  await newWorkspace(page, "priced", "fix the login");
  await page.getByRole("tab", { name: "Activity" }).click();
  await expect(page.getByRole("region", { name: "Activity" })).toContainText(
    "claude finished its turn, 12.5k tokens, about $0.03",
  );

  expect(errors).toEqual([]);
});
