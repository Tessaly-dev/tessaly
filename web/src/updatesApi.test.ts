// SPDX-License-Identifier: Apache-2.0
import { describe, expect, it } from "vitest";
import { safeChangelog, updatesApi } from "./updatesApi";

describe("updatesApi", () => {
  it("reads the status and sends the switch", async () => {
    const seen: { url: string; init?: RequestInit }[] = [];
    const fetcher = (async (url: string, init?: RequestInit) => {
      seen.push({ url, init });
      return new Response(JSON.stringify({ enabled: false }), { status: 200 });
    }) as typeof fetch;
    const api = updatesApi(fetcher);
    await api.status();
    await api.setEnabled(false);
    expect(seen[0].url).toBe("/api/v1/updates");
    expect(seen[1].init?.method).toBe("PUT");
    expect(seen[1].init?.body).toBe('{"enabled":false}');
  });

  it("throws the daemon's error", async () => {
    const fetcher = (async () =>
      new Response(JSON.stringify({ error: "turned off in config.toml" }), { status: 409 })) as unknown as typeof fetch;
    await expect(updatesApi(fetcher).setEnabled(true)).rejects.toThrow("turned off in config.toml");
  });
});

describe("safeChangelog", () => {
  it("keeps only the tessaly.dev changelog", () => {
    expect(safeChangelog("https://tessaly.dev/changelog/#v0.2.0")).toBe("https://tessaly.dev/changelog/#v0.2.0");
    expect(safeChangelog("http://tessaly.dev/changelog/")).toBeNull();
    expect(safeChangelog("https://tessaly.dev.evil.example/changelog/")).toBeNull();
    expect(safeChangelog("javascript:alert(1)")).toBeNull();
    expect(safeChangelog("")).toBeNull();
    expect(safeChangelog("https://github.com/Tessaly-dev/tessaly/releases?q=nightly&expanded=true")).not.toBeNull();
    expect(safeChangelog("https://github.com/evil/tessaly/releases?q=nightly&expanded=true")).toBeNull();
  });
});
