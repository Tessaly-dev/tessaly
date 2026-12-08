// SPDX-License-Identifier: Apache-2.0
import type { ScriptStatus } from "./scriptsApi";
import { apiFetch, errorFrom } from "./http";

export type Workspace = {
  id: number;
  repoId: number;
  slug: string;
  branch: string;
  base: string;
  path: string;
  state: string;
  error?: string;
  createdAt: string;
  agent?: string;
  exitCode?: number;
  // How the last run ended: "exited", "stopped" or "interrupted".
  ended?: string;
  // True when the agent waits for you. A chat agent says so. A terminal
  // agent counts as waiting once it has been quiet for a few seconds.
  waiting?: boolean;
  // True when a chat agent waits for you to answer a permission request.
  approval?: boolean;
  // True when the last run spoke ACP, so it shows as a chat.
  chat?: boolean;
  // The pull request opened from the branch, if any.
  prUrl?: string;
  // The CI status of that pull request, once Tessaly has asked.
  checks?: ChecksSummary;
  // The last script run since tess started, such as setup.
  script?: ScriptStatus;
  // How much the agent may do without asking: "supervised", "auto-edit"
  // or "full".
  permissionMode?: string;
};

export type Check = { name: string; bucket: "pass" | "fail" | "pending" | "skipping" | "cancel"; link?: string };

export type ChecksSummary = {
  state?: "pass" | "fail" | "pending" | "none";
  checks?: Check[] | null;
  // The pull request's state: "open", "merged" or "closed".
  prState?: "open" | "merged" | "closed";
  // Why the last update failed. The previous checks stay.
  error?: string;
  updatedAt: string;
};

// resume, when set, is the command that picks up the agent's last session.
// source is "config" for agents from config.toml and "ui" for agents added
// in Settings.
// chat is true for an agent that speaks ACP, which Tessaly shows as a chat.
export type Agent = { name: string; command: string[]; resume?: string[]; chat?: boolean; source?: "config" | "ui" };

// Start is where a new workspace starts other than HEAD: a base branch, or
// an open pull request, whose branch shipping then pushes to.
export type Start = { base: string } | { pr: number };

// CreateOptions are the choices for a new workspace other than its name.
// permissionMode left out means the default from Settings.
export type CreateOptions = { base?: string; pr?: number; permissionMode?: string };

export type WorkspacesApi = {
  list(): Promise<Workspace[]>;
  // from is where to start: a branch as listBranches names it, or an open
  // pull request by number. Left out means the repository's current HEAD.
  create(repoId: number, name: string, from?: CreateOptions): Promise<Workspace>;
  archive(id: number): Promise<Workspace>;
  agents(): Promise<Agent[]>;
  start(id: number, agent: string, prompt: string): Promise<Workspace>;
  stop(id: number): Promise<Workspace>;
  resume(id: number): Promise<Workspace>;
};

export function workspacesApi(fetcher: typeof fetch = apiFetch): WorkspacesApi {
  return {
    async list() {
      const res = await fetcher("/api/v1/workspaces", { headers: { Accept: "application/json" } });
      if (!res.ok) throw await errorFrom(res, "listing workspaces");
      return (await res.json()) as Workspace[];
    },

    async create(repoId: number, name: string, from?: CreateOptions) {
      const res = await fetcher("/api/v1/workspaces", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ repoId, name, ...from }),
      });
      if (!res.ok) throw await errorFrom(res, "creating the workspace");
      return (await res.json()) as Workspace;
    },

    async archive(id: number) {
      const res = await fetcher(`/api/v1/workspaces/${encodeURIComponent(String(id))}/archive`, { method: "POST" });
      if (!res.ok) throw await errorFrom(res, "archiving the workspace");
      return (await res.json()) as Workspace;
    },

    async agents() {
      const res = await fetcher("/api/v1/agents", { headers: { Accept: "application/json" } });
      if (!res.ok) throw await errorFrom(res, "listing agents");
      return (await res.json()) as Agent[];
    },

    async start(id: number, agent: string, prompt: string) {
      const res = await fetcher(`/api/v1/workspaces/${encodeURIComponent(String(id))}/start`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ agent, prompt }),
      });
      if (!res.ok) throw await errorFrom(res, "starting the agent");
      return (await res.json()) as Workspace;
    },

    async stop(id: number) {
      const res = await fetcher(`/api/v1/workspaces/${encodeURIComponent(String(id))}/stop`, { method: "POST" });
      if (!res.ok) throw await errorFrom(res, "stopping the agent");
      return (await res.json()) as Workspace;
    },

    async resume(id: number) {
      const res = await fetcher(`/api/v1/workspaces/${encodeURIComponent(String(id))}/resume`, { method: "POST" });
      if (!res.ok) throw await errorFrom(res, "resuming the agent");
      return (await res.json()) as Workspace;
    },
  };
}

// slugify turns a task title into a workspace name the daemon accepts:
// 1 to 48 of [a-z0-9-], starting with a letter or digit.
export function slugify(title: string): string {
  return title
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+/, "")
    .slice(0, 48)
    .replace(/-+$/, "");
}

// nameFromTask suggests a workspace name from the first words of a task, so
// "Fix the login redirect loop after..." becomes "fix-the-login-redirect-loop".
export function nameFromTask(task: string): string {
  return slugify(task.trim().split(/\s+/).slice(0, 5).join(" "));
}
