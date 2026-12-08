// SPDX-License-Identifier: Apache-2.0
import { apiFetch, errorFrom } from "./http";

// Entry is one line of a workspace's activity log.
export type Entry = {
  id: number;
  workspaceId: number;
  at: string;
  kind: string;
  summary: string;
  data?: Record<string, string>;
};

// Checkpoint is a snapshot of a workspace's files.
export type Checkpoint = {
  id: number;
  workspaceId: number;
  at: string;
  reason: string;
  commit: string;
  files: number;
  added: number;
  removed: number;
  changes: string;
};

// kindLabels names each kind of event. Every kind the daemon emits needs a
// label here: a Go test (internal/events) checks it.
export const kindLabels: Record<string, string> = {
  "workspace.created": "Workspace created",
  "workspace.failed": "Workspace failed",
  "workspace.archived": "Archived",
  "agent.started": "Agent started",
  "agent.resumed": "Agent resumed",
  "agent.waiting": "Waiting for you",
  "agent.approval": "Asked permission",
  "agent.stopped": "Agent stopped",
  "agent.exited": "Agent exited",
  "agent.tool": "Tool",
  "agent.turn": "Turn ended",
  "agent.permissions": "Permissions changed",
  "checkpoint.taken": "Checkpoint",
  "checkpoint.restored": "Checkpoint restored",
  "pr.opened": "Pull request opened",
  "pr.pushed": "Pushed",
  "pr.checks": "Checks",
  "pr.state": "Pull request",
  "push.sent": "Notification sent",
  "script.started": "Script started",
  "script.exited": "Script ended",
};

// label returns the name of kind, or the kind itself for one this UI does
// not know yet.
export function label(kind: string): string {
  return kindLabels[kind] ?? kind;
}

const base = (id: number) => `/api/v1/workspaces/${encodeURIComponent(String(id))}`;

// fetchActivity returns the newest entries, or those before the entry ID
// before.
export async function fetchActivity(id: number, before?: number, fetcher: typeof fetch = apiFetch): Promise<Entry[]> {
  const q = before ? `?before=${encodeURIComponent(String(before))}` : "";
  const res = await fetcher(`${base(id)}/activity${q}`);
  if (!res.ok) throw await errorFrom(res, "loading activity");
  return (await res.json()) as Entry[];
}

// fetchCheckpoints returns the workspace's checkpoints, newest first.
export async function fetchCheckpoints(id: number, fetcher: typeof fetch = apiFetch): Promise<Checkpoint[]> {
  const res = await fetcher(`${base(id)}/checkpoints`);
  if (!res.ok) throw await errorFrom(res, "loading checkpoints");
  return (await res.json()) as Checkpoint[];
}

// restoreCheckpoint rolls the files back to checkpoint cp. It returns the
// checkpoint that holds the files from before, to undo it.
export async function restoreCheckpoint(id: number, cp: number, fetcher: typeof fetch = apiFetch): Promise<Checkpoint> {
  const res = await fetcher(`${base(id)}/checkpoints/${encodeURIComponent(String(cp))}/restore`, { method: "POST" });
  if (!res.ok) throw await errorFrom(res, "restoring the checkpoint");
  return (await res.json()) as Checkpoint;
}

// mergeEntries adds fresh entries to the list, newest first, without
// repeats.
export function mergeEntries(list: Entry[], fresh: Entry[]): Entry[] {
  const seen = new Set(list.map((e) => e.id));
  return [...fresh.filter((e) => !seen.has(e.id)), ...list].sort((a, b) => b.id - a.id);
}

// timeOf shows when an entry happened, as a local time, with the date when
// it is not today.
export function timeOf(at: string, now = new Date()): string {
  const d = new Date(at);
  const time = d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
  return d.toDateString() === now.toDateString() ? time : `${d.toLocaleDateString()} ${time}`;
}
