// SPDX-License-Identifier: Apache-2.0
import { apiFetch, errorFrom } from "./http";
import type { Workspace } from "./workspaces";

// PermissionMode says how much an agent may do without asking you.
export type PermissionMode = "supervised" | "auto-edit" | "full";

export const permissionModes: { mode: PermissionMode; label: string; hint: string }[] = [
  { mode: "supervised", label: "Supervised", hint: "The agent asks you before it edits a file or runs a command." },
  {
    mode: "auto-edit",
    label: "Auto-accept edits",
    hint: "The agent reads and edits files in its workspace without asking. It still asks before it runs commands, deletes files or goes online.",
  },
  {
    mode: "full",
    label: "Full access",
    hint: "The agent does anything without asking, including running commands. Use it only for work you trust. Turning it on asks for your passkey.",
  },
];

export function modeLabel(mode: string | undefined): string {
  return permissionModes.find((m) => m.mode === mode)?.label ?? "Supervised";
}

export type PermissionsApi = {
  // getDefault returns the mode new workspaces start in.
  getDefault(): Promise<PermissionMode>;
  setDefault(mode: PermissionMode): Promise<PermissionMode>;
  setWorkspace(id: number, mode: PermissionMode): Promise<Workspace>;
};

export function permissionsApi(fetcher: typeof fetch = apiFetch): PermissionsApi {
  async function put(path: string, mode: PermissionMode) {
    const res = await fetcher(path, {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ mode }),
    });
    if (!res.ok) throw await errorFrom(res, "saving the permission mode");
    return res.json();
  }
  return {
    async getDefault() {
      const res = await fetcher("/api/v1/permissions", { headers: { Accept: "application/json" } });
      if (!res.ok) throw await errorFrom(res, "loading the permission mode");
      return ((await res.json()) as { mode: PermissionMode }).mode;
    },
    async setDefault(mode) {
      return ((await put("/api/v1/permissions", mode)) as { mode: PermissionMode }).mode;
    },
    async setWorkspace(id, mode) {
      return (await put(`/api/v1/workspaces/${encodeURIComponent(String(id))}/permissions`, mode)) as Workspace;
    },
  };
}
