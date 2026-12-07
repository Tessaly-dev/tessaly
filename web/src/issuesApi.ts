// SPDX-License-Identifier: Apache-2.0
import { apiFetch, errorFrom } from "./http";

// Issue is an open issue on a tracker. Its title and body were written by
// others, so React renders them as text only.
export type Issue = { ref: string; label: string; title: string; url: string };

// IssueDetail adds the agent's first prompt, which the daemon builds with
// the issue's text marked as untrusted.
export type IssueDetail = Issue & { body?: string; prompt: string };

// Source is where issues come from: the repo's GitHub issues, or Linear
// when its extension is on.
export type Source = "github" | "linear";

// LinearStatus is the Linear extension's settings. The key never comes
// back, only whether one is saved.
export type LinearStatus = { enabled: boolean; team: string; hasKey: boolean };

export type IssuesApi = {
  list(source: Source, repoId: number, query: string): Promise<Issue[]>;
  get(source: Source, repoId: number, ref: string): Promise<IssueDetail>;
  linear(): Promise<LinearStatus>;
  setLinear(enabled: boolean, team: string): Promise<LinearStatus>;
  setLinearKey(key: string): Promise<LinearStatus>;
  removeLinearKey(): Promise<LinearStatus>;
};

const json = { headers: { Accept: "application/json" } };

export function issuesApi(fetcher: typeof fetch = apiFetch): IssuesApi {
  const base = (source: Source, repoId: number) =>
    source === "linear" ? "/api/v1/linear/issues" : `/api/v1/repos/${encodeURIComponent(String(repoId))}/issues`;
  async function status(res: Response, doing: string) {
    if (!res.ok) throw await errorFrom(res, doing);
    return (await res.json()) as LinearStatus;
  }
  function put(path: string, body: unknown) {
    return fetcher(path, { method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
  }
  return {
    async list(source, repoId, query) {
      const q = query.trim() ? `?q=${encodeURIComponent(query.trim())}` : "";
      const res = await fetcher(base(source, repoId) + q, json);
      if (!res.ok) throw await errorFrom(res, "listing issues");
      return (await res.json()) as Issue[];
    },

    async get(source, repoId, ref) {
      const res = await fetcher(`${base(source, repoId)}/${encodeURIComponent(ref)}`, json);
      if (!res.ok) throw await errorFrom(res, "reading the issue");
      return (await res.json()) as IssueDetail;
    },

    async linear() {
      return status(await fetcher("/api/v1/extensions/linear", json), "reading the Linear settings");
    },

    async setLinear(enabled, team) {
      return status(await put("/api/v1/extensions/linear", { enabled, team }), "saving the Linear settings");
    },

    async setLinearKey(key) {
      return status(await put("/api/v1/extensions/linear/key", { key }), "saving the Linear API key");
    },

    async removeLinearKey() {
      return status(await fetcher("/api/v1/extensions/linear/key", { method: "DELETE" }), "removing the Linear API key");
    },
  };
}
