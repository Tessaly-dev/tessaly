// SPDX-License-Identifier: Apache-2.0
import { describe, expect, it } from "vitest";
import { attention, groupForBoard, groupForHome, nextStep, reason } from "./attention";
import type { Workspace } from "./workspaces";

function ws(over: Partial<Workspace>): Workspace {
  return { id: 1, repoId: 1, slug: "w", branch: "tess/w", base: "", path: "", state: "ready", createdAt: "", ...over };
}

describe("attention", () => {
  it.each([
    [{ state: "running", waiting: true }, "input", "Quiet for a few seconds, probably waiting for your reply"],
    [{ state: "exited", ended: "interrupted", exitCode: -1 }, "input", "Cut off when tess stopped"],
    [{ state: "exited", ended: "exited", exitCode: 0 }, "review", "Finished"],
    [{ state: "exited", ended: "stopped", exitCode: -1 }, "review", "Stopped by you"],
    [{ state: "exited", ended: "exited", exitCode: 2 }, "failed", "Exited with code 2"],
    [{ state: "failed", error: "git said no" }, "failed", "git said no"],
    [{ state: "running" }, "running", "Working"],
    [{ state: "ready" }, "idle", "No agent has run yet"],
    [{ state: "creating" }, "idle", "Setting up the worktree"],
    [{ state: "archived" }, "archived", "Archived"],
  ] as [Partial<Workspace>, string, string][])("%o is %s", (over, want, why) => {
    expect(attention(ws(over))).toBe(want);
    expect(reason(ws(over))).toBe(why);
  });

  it("treats a run from before tess kept how runs end by its exit code", () => {
    expect(attention(ws({ state: "exited", exitCode: 0 }))).toBe("review");
    expect(attention(ws({ state: "exited", exitCode: 1 }))).toBe("failed");
  });
});

describe("groupForHome", () => {
  it("orders groups by urgency, keeps list order, and leaves out archived and empty groups", () => {
    const list = [
      ws({ id: 1, state: "running" }),
      ws({ id: 2, state: "exited", exitCode: 0 }),
      ws({ id: 3, state: "running", waiting: true }),
      ws({ id: 4, state: "archived" }),
      ws({ id: 5, state: "exited", exitCode: 0 }),
    ];
    expect(groupForHome(list).map((g) => [g.key, g.items.map((w) => w.id)])).toEqual([
      ["input", [3]],
      ["review", [2, 5]],
      ["running", [1]],
    ]);
  });
});

describe("groupForBoard", () => {
  it("keeps every column, archived and empty ones too, in stage order", () => {
    const list = [ws({ id: 1, state: "archived" }), ws({ id: 2, state: "running" })];
    expect(groupForBoard(list).map((c) => [c.key, c.items.map((w) => w.id)])).toEqual([
      ["idle", []],
      ["running", [2]],
      ["input", []],
      ["review", []],
      ["failed", []],
      ["archived", [1]],
    ]);
  });
});

describe("reason with a pull request", () => {
  it("names the check status", () => {
    const done = ws({ state: "exited", exitCode: 0, prUrl: "https://github.com/a/b/pull/1" });
    expect(reason(done)).toBe("Pull request open");
    expect(reason({ ...done, checks: { state: "fail", updatedAt: "" } })).toBe("Pull request open, checks failing");
    expect(reason({ ...done, checks: { state: "pending", updatedAt: "" } })).toBe("Pull request open, checks running");
    expect(reason({ ...done, checks: { state: "pass", updatedAt: "" } })).toBe("Pull request open, checks passed");
    expect(attention({ ...done, checks: { state: "fail", updatedAt: "" } })).toBe("review");
    // Shipped by hand, with no agent run.
    const manual = ws({ state: "ready", prUrl: "https://github.com/a/b/pull/2" });
    expect(attention(manual)).toBe("review");
    expect(reason(manual)).toBe("Pull request open");
  });
});

describe("nextStep", () => {
  it("gives one action per stage", () => {
    expect(nextStep(ws({ state: "running", waiting: true }))).toEqual({ label: "Reply", tab: "agent", primary: true });
    expect(nextStep(ws({ state: "exited", exitCode: 0 }))).toEqual({ label: "Review changes", tab: "changes", primary: true });
    expect(nextStep(ws({ state: "exited", exitCode: 0, prUrl: "https://github.com/a/b/pull/1" }))?.tab).toBe("pr");
    expect(nextStep(ws({ state: "exited", exitCode: 2 }))?.label).toBe("See output");
    expect(nextStep(ws({ state: "running" }))?.label).toBe("Watch");
    expect(nextStep(ws({ state: "ready" }))?.label).toBe("Start agent");
    expect(nextStep(ws({ state: "archived" }))).toBeNull();
  });
});

describe("an agent waiting for setup", () => {
  it("counts as working and says so", () => {
    const w = ws({ state: "ready", script: { name: "setup", running: true, queued: "claude" } });
    expect(attention(w)).toBe("running");
    expect(reason(w)).toBe("Running setup. claude starts when it ends");
  });
});
