// SPDX-License-Identifier: Apache-2.0
import { describe, expect, it, vi } from "vitest";
import { scriptsApi } from "./scriptsApi";

function reply(status: number, body: unknown): typeof fetch {
  return vi.fn(async () => new Response(JSON.stringify(body), { status })) as unknown as typeof fetch;
}

describe("scriptsApi", () => {
  it("trusts by hash", async () => {
    const fetcher = reply(200, { exists: true, trusted: true });
    await scriptsApi(fetcher).trust(3, "abc");
    expect(fetcher).toHaveBeenCalledWith("/api/v1/repos/3/scripts/trust", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ hash: "abc" }),
    });
  });

  it("runs and stops scripts in a workspace", async () => {
    const fetcher = reply(200, { name: "dev", running: true });
    await expect(scriptsApi(fetcher).run(5, "dev")).resolves.toEqual({ name: "dev", running: true });
    expect(fetcher).toHaveBeenCalledWith("/api/v1/workspaces/5/scripts/dev/run", { method: "POST" });
    await scriptsApi(fetcher).stop(5);
    expect(fetcher).toHaveBeenLastCalledWith("/api/v1/workspaces/5/scripts/stop", { method: "POST" });
  });

  it("uses the daemon's error message", async () => {
    await expect(scriptsApi(reply(409, { error: "review and trust this repository's scripts first" })).run(1, "test")).rejects.toThrow(
      "trust",
    );
    await expect(scriptsApi(reply(500, "oops")).get(1)).rejects.toThrow("loading the scripts failed: 500");
  });
});
