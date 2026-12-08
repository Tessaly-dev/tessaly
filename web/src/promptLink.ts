// SPDX-License-Identifier: Apache-2.0

// A prompt link opens the New workspace form with a drafted task, such as
// /?task=Fix+the+login+loop&repo=app&agent=claude&base=main
// Anyone can write such a link, so the draft only fills in the form. It never
// creates a workspace or starts an agent: you read it and press the button.

export type Draft = {
  task: string;
  repo?: string;
  agent?: string;
  base?: string;
};

// Limits keep a link from filling the form with more than a person reads.
export const maxTask = 8000;
const maxName = 200;

// The query keys a prompt link uses. Reading a link removes them all.
const keys = ["task", "repo", "agent", "base"];

// readDraft reads a drafted task from a page address's query, or returns
// null when the address has none. The task is plain text with control
// characters taken out, cut to maxTask. A repository, agent or branch name
// that does not look like a name is dropped. The form only uses names you
// already have, so a link cannot add a repository or an agent.
export function readDraft(search: string): Draft | null {
  const params = new URLSearchParams(search);
  if (!params.has("task") && !params.has("repo")) return null;
  const draft: Draft = { task: cleanText(params.get("task") ?? "").slice(0, maxTask) };
  const repo = cleanName(params.get("repo"));
  const agent = cleanName(params.get("agent"));
  const base = cleanName(params.get("base"));
  if (repo) draft.repo = repo;
  if (agent) draft.agent = agent;
  if (base) draft.base = base;
  return draft;
}

// withoutDraft returns the page address without a prompt link's keys, so a
// reload or a shared address does not draft the task again.
export function withoutDraft(path: string, search: string, hash: string): string {
  const params = new URLSearchParams(search);
  for (const k of keys) params.delete(k);
  const rest = params.toString();
  return path + (rest ? `?${rest}` : "") + hash;
}

// cleanText keeps new lines and tabs, and takes out other control
// characters and the ones that change the direction of text, which can hide
// what a prompt says.
function cleanText(s: string): string {
  return s
    .replace(/\r\n?/g, "\n")
    .replace(/[\u0000-\u0008\u000B-\u001F\u007F-\u009F‎‏‪-‮⁦-⁩]/g, "")
    .trim();
}

// cleanName accepts a repository, agent or branch name: letters, digits and
// . _ - / @ + only.
function cleanName(s: string | null): string | undefined {
  const v = (s ?? "").trim();
  if (!v || v.length > maxName || !/^[\w.@+/-]+$/.test(v)) return undefined;
  return v;
}
