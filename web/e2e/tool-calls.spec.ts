// SPDX-License-Identifier: Apache-2.0
import { chmodSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { expect, test } from "@playwright/test";
import { startDaemon, type Daemon } from "./daemon";
import { addRepo, newWorkspace } from "./ui";

let daemon: Daemon;
let bin: string;

// A fake "claude" that acts like Claude Code with hooks: it reads the
// command from the --settings file Tessaly passes, and runs it with the
// JSON Claude Code sends after a tool call and at the end of a turn,
// with a transcript that records the turn's token usage.
const fakeClaude = `#!/bin/sh
settings="$2"
hook=$(sed -n 's/.*"command": "\\(.*\\)".*/\\1/p' "$settings" | head -n 1)
printf '{"hook_event_name":"PostToolUse","tool_name":"Bash","tool_input":{"command":"go test ./..."},"cwd":"%s"}' "$PWD" | sh -c "$hook"
printf '{"hook_event_name":"PostToolUse","tool_name":"Edit","tool_input":{"file_path":"%s/login.go"},"cwd":"%s"}' "$PWD" "$PWD" | sh -c "$hook"
transcript="$(mktemp -d)/session.jsonl"
printf '{"type":"user","message":{"content":"fix it"}}\n{"type":"assistant","message":{"id":"m1","model":"claude-x","usage":{"input_tokens":1200,"output_tokens":300,"cache_read_input_tokens":11000}}}\n' > "$transcript"
printf '{"hook_event_name":"Stop","transcript_path":"%s"}' "$transcript" | sh -c "$hook"
echo "task: $3"
exec cat
`;

test.beforeAll(async () => {
  bin = mkdtempSync(path.join(tmpdir(), "tess-e2e-bin-"));
  writeFileSync(path.join(bin, "claude"), fakeClaude);
  chmodSync(path.join(bin, "claude"), 0o755);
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
