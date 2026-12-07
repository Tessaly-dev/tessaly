// SPDX-License-Identifier: Apache-2.0
import { apiFetch, errorFrom } from "./http";

// Issue is an open issue on a repo's tracker. Its title and body were
// written by others, so React renders them as text only.
export type Issue = { ref: string; label: string; title: string; url: string };

// IssueDetail adds the agent's first prompt, which the daemon builds with
// the issue's text marked as untrusted.
export type IssueDetail = Issue & { body?: string; prompt: string };

export type IssuesApi = {
  list(repoId: number, query: string): Promise<Issue[]>;
  get(repoId: number, ref: string): Promise<IssueDetail>;
};

export function issuesApi(fetcher: typeof fetch = apiFetch): IssuesApi {
  const base = (repoId: number) => `/api/v1/repos/${encodeURIComponent(String(repoId))}/issues`;
  return {
    async list(repoId, query) {
      const q = query.trim() ? `?q=${encodeURIComponent(query.trim())}` : "";
      const res = await fetcher(base(repoId) + q, { headers: { Accept: "application/json" } });
      if (!res.ok) throw await errorFrom(res, "listing issues");
      return (await res.json()) as Issue[];
    },

    async get(repoId, ref) {
      const res = await fetcher(`${base(repoId)}/${encodeURIComponent(ref)}`, { headers: { Accept: "application/json" } });
      if (!res.ok) throw await errorFrom(res, "reading the issue");
      return (await res.json()) as IssueDetail;
    },
  };
}
