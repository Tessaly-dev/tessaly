// SPDX-License-Identifier: Apache-2.0

import { apiFetch, errorFrom } from "./http";

// ScriptName is one of the scripts a repo's .tessaly/scripts.toml can hold.
export type ScriptName = "setup" | "dev" | "test" | "cleanup";

export const scriptNames: ScriptName[] = ["setup", "dev", "test", "cleanup"];

export type Scripts = Record<ScriptName, string>;

// ScriptsView is a repo's scripts file. It runs only while trusted is true,
// which needs you to trust its exact content again after any change.
export type ScriptsView = {
  exists: boolean;
  scripts: Scripts;
  content: string;
  hash: string;
  trusted: boolean;
  // error says what is wrong in the file, such as a typo.
  error?: string;
};

// ScriptStatus is a workspace's last script run.
export type ScriptStatus = { name: ScriptName; running: boolean; exitCode?: number; queued?: string };

export type ScriptsApi = {
  get(repoId: number): Promise<ScriptsView>;
  save(repoId: number, scripts: Scripts): Promise<ScriptsView>;
  trust(repoId: number, hash: string): Promise<ScriptsView>;
  run(workspaceId: number, name: ScriptName): Promise<ScriptStatus>;
  stop(workspaceId: number): Promise<ScriptStatus>;
};

const repo = (id: number) => `/api/v1/repos/${encodeURIComponent(String(id))}/scripts`;
const ws = (id: number) => `/api/v1/workspaces/${encodeURIComponent(String(id))}/scripts`;
const json = { "Content-Type": "application/json" };

export function scriptsApi(fetcher: typeof fetch = apiFetch): ScriptsApi {
  async function call<T>(url: string, init: RequestInit, action: string): Promise<T> {
    const res = await fetcher(url, init);
    if (!res.ok) throw await errorFrom(res, action);
    return (await res.json()) as T;
  }
  return {
    get: (id) => call(repo(id), { headers: { Accept: "application/json" } }, "loading the scripts"),
    save: (id, scripts) =>
      call(repo(id), { method: "PUT", headers: json, body: JSON.stringify(scripts) }, "saving the scripts"),
    trust: (id, hash) =>
      call(`${repo(id)}/trust`, { method: "POST", headers: json, body: JSON.stringify({ hash }) }, "trusting the scripts"),
    run: (id, name) => call(`${ws(id)}/${encodeURIComponent(name)}/run`, { method: "POST" }, `running ${name}`),
    stop: (id) => call(`${ws(id)}/stop`, { method: "POST" }, "stopping the script"),
  };
}
