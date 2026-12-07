// SPDX-License-Identifier: Apache-2.0

import { apiFetch, errorFrom } from "./http";

export type Repo = { id: number; name: string; path: string; addedAt: string };

export type ReposApi = {
  list(): Promise<Repo[]>;
  add(path: string): Promise<Repo>;
  remove(id: number): Promise<void>;
};

export function reposApi(fetcher: typeof fetch = apiFetch): ReposApi {
  return {
    async list() {
      const res = await fetcher("/api/v1/repos", { headers: { Accept: "application/json" } });
      if (!res.ok) throw await errorFrom(res, "listing repos");
      return (await res.json()) as Repo[];
    },

    async add(path: string) {
      const res = await fetcher("/api/v1/repos", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ path }),
      });
      if (!res.ok) throw await errorFrom(res, "adding the repo");
      return (await res.json()) as Repo;
    },

    async remove(id: number) {
      const res = await fetcher(`/api/v1/repos/${encodeURIComponent(String(id))}`, { method: "DELETE" });
      if (!res.ok) throw await errorFrom(res, "removing the repo");
    },
  };
}

// Branch is a local branch, such as "main", or a remote-tracking branch,
// such as "origin/release".
export type Branch = { name: string; remote?: boolean };

// Branches are a repository's branches, and the one its HEAD is on, or ""
// when HEAD is detached.
export type Branches = { current: string; branches: Branch[] };

export type ListBranches = (repoId: number) => Promise<Branches>;

// listBranches reads a repository's branches, for picking where a new
// workspace starts.
export function listBranches(fetcher: typeof fetch = apiFetch): ListBranches {
  return async (repoId: number) => {
    const res = await fetcher(`/api/v1/repos/${encodeURIComponent(String(repoId))}/branches`, { headers: { Accept: "application/json" } });
    if (!res.ok) throw await errorFrom(res, "listing branches");
    return (await res.json()) as Branches;
  };
}

// Pull is an open pull request to start a workspace from. Its title was
// written by others, so React renders it as text only.
export type Pull = { number: number; title: string; url: string; headBranch: string; headSha: string; fork?: boolean };

export type ListPulls = (repoId: number, query: string) => Promise<Pull[]>;

// listPulls reads a repository's open pull requests, narrowed by query.
export function listPulls(fetcher: typeof fetch = apiFetch): ListPulls {
  return async (repoId: number, query: string) => {
    const q = query.trim() ? `?q=${encodeURIComponent(query.trim())}` : "";
    const res = await fetcher(`/api/v1/repos/${encodeURIComponent(String(repoId))}/pulls${q}`, { headers: { Accept: "application/json" } });
    if (!res.ok) throw await errorFrom(res, "listing pull requests");
    return (await res.json()) as Pull[];
  };
}
