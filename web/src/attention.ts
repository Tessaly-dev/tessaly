// SPDX-License-Identifier: Apache-2.0
import type { Workspace } from "./workspaces";

// Attention says what a workspace needs from you, most urgent first.
export type Attention = "input" | "review" | "failed" | "running" | "idle" | "archived";

// The home list shows these groups, in this order. Archived work is left out.
export const homeGroups: { key: Attention; title: string }[] = [
  { key: "input", title: "Waiting for your reply" },
  { key: "review", title: "Ready to review" },
  { key: "failed", title: "Failed" },
  { key: "running", title: "Working" },
  { key: "idle", title: "Not started" },
];

// statusText is the short label on a workspace's status chip.
export const statusText: Record<Attention, string> = {
  input: "Waiting for you",
  review: "Ready to review",
  failed: "Failed",
  running: "Working",
  idle: "Not started",
  archived: "Archived",
};

// WorkspaceTab is a view of one workspace.
export type WorkspaceTab = "agent" | "changes" | "pr" | "activity" | "scripts";

// nextStep is the one action that moves a workspace forward, and the tab it
// opens. Archived work has none.
export function nextStep(ws: Workspace): { label: string; tab: WorkspaceTab; primary: boolean } | null {
  switch (attention(ws)) {
    case "input":
      return { label: "Reply", tab: "agent", primary: true };
    case "review":
      return ws.prUrl
        ? { label: "See pull request", tab: "pr", primary: false }
        : { label: "Review changes", tab: "changes", primary: true };
    case "failed":
      return { label: "See output", tab: "agent", primary: false };
    case "running":
      return { label: "Watch", tab: "agent", primary: false };
    case "idle":
      return { label: "Start agent", tab: "agent", primary: false };
    default:
      return null;
  }
}

export function attention(ws: Workspace): Attention {
  switch (ws.state) {
    case "archived":
      return "archived";
    case "failed":
      return "failed";
    case "running":
      return ws.waiting ? "input" : "running";
    case "exited":
      if (ws.ended === "interrupted") return "input";
      if (ws.ended === "stopped" || ws.exitCode === 0) return "review";
      return "failed";
    default:
      // An agent waiting for setup counts as working.
      if (ws.script?.queued) return "running";
      // A workspace shipped by hand, with no agent run, waits for review too.
      return ws.prUrl ? "review" : "idle";
  }
}

// statusLabel is the status chip text for ws. A permission request gets its
// own label, so you know an answer unblocks the agent.
export function statusLabel(ws: Workspace): string {
  return ws.state === "running" && ws.approval ? "Needs your approval" : statusText[attention(ws)];
}

// reason is one short line on why a workspace sits in its group.
export function reason(ws: Workspace): string {
  switch (ws.state) {
    case "creating":
      return "Setting up the worktree";
    case "ready":
      if (ws.script?.queued) return `Running setup. ${ws.script.queued} starts when it ends`;
      return ws.prUrl ? prReason(ws) : "No agent has run yet";
    case "running":
      if (ws.approval) return `${ws.agent ?? "The agent"} asks permission`;
      if (ws.waiting) return ws.chat ? "Waiting for your reply" : "Quiet for a few seconds, probably waiting for your reply";
      return "Working";
    case "failed":
      return ws.error || "Failed";
    case "archived":
      return "Archived";
  }
  if (ws.ended === "interrupted") return "Cut off when tess stopped";
  if (ws.prUrl) return prReason(ws);
  if (ws.ended === "stopped") return "Stopped by you";
  if (ws.exitCode === 0) return "Finished";
  return `Exited with code ${ws.exitCode ?? "unknown"}`;
}

// prReason sums up a workspace whose pull request is open.
function prReason(ws: Workspace): string {
  switch (ws.checks?.state) {
    case "fail":
      return "Pull request open, checks failing";
    case "pending":
      return "Pull request open, checks running";
    case "pass":
      return "Pull request open, checks passed";
    default:
      return "Pull request open";
  }
}

// groupForHome sorts workspaces into the home groups, keeping the list's
// order inside each group, and drops empty groups.
export function groupForHome(list: Workspace[]): { key: Attention; title: string; items: Workspace[] }[] {
  return homeGroups
    .map((g) => ({ ...g, items: list.filter((ws) => attention(ws) === g.key) }))
    .filter((g) => g.items.length > 0);
}

// The board shows every stage as a column, in the order work moves through.
export const boardColumns: { key: Attention; title: string }[] = [
  { key: "idle", title: "Not started" },
  { key: "running", title: "Working" },
  { key: "input", title: "Waiting for you" },
  { key: "review", title: "Ready to review" },
  { key: "failed", title: "Failed" },
  { key: "archived", title: "Archived" },
];

// groupForBoard sorts workspaces into every board column, empty ones included.
export function groupForBoard(list: Workspace[]): { key: Attention; title: string; items: Workspace[] }[] {
  return boardColumns.map((c) => ({ ...c, items: list.filter((ws) => attention(ws) === c.key) }));
}
