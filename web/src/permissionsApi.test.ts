// SPDX-License-Identifier: Apache-2.0
import { describe, expect, it, vi } from "vitest";
import { modeLabel, permissionsApi } from "./permissionsApi";

describe("permissionsApi", () => {
  it("reads and sets modes", async () => {
    const fetcher = vi.fn(async (_url: RequestInfo | URL, _init?: RequestInit) => new Response(JSON.stringify({ mode: "full", id: 3 })));
    const api = permissionsApi(fetcher as unknown as typeof fetch);
    expect(await api.getDefault()).toBe("full");
    expect(await api.setDefault("full")).toBe("full");
    expect(fetcher.mock.calls[1][0]).toBe("/api/v1/permissions");
    expect(fetcher.mock.calls[1][1]).toMatchObject({ method: "PUT", body: '{"mode":"full"}' });
    await api.setWorkspace(3, "auto-edit");
    expect(fetcher.mock.calls[2][0]).toBe("/api/v1/workspaces/3/permissions");
  });

  it("turns errors into messages", async () => {
    const fetcher = vi.fn(async () => new Response(JSON.stringify({ error: "confirm with one of your passkeys first" }), { status: 403 }));
    await expect(permissionsApi(fetcher as unknown as typeof fetch).setDefault("full")).rejects.toThrow(/passkeys/);
  });

  it("labels modes", () => {
    expect(modeLabel("auto-edit")).toBe("Auto-accept edits");
    expect(modeLabel(undefined)).toBe("Supervised");
  });
});
