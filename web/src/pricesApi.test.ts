// SPDX-License-Identifier: Apache-2.0
import { describe, expect, it, vi } from "vitest";
import { pricesApi } from "./pricesApi";

describe("pricesApi", () => {
  it("sends prices to the right paths", async () => {
    const fetcher = vi.fn(async () => new Response("[]", { status: 200 }));
    const api = pricesApi(fetcher as unknown as typeof fetch);
    await api.list();
    await api.set("org/model 1", {
      input: 1,
      output: 2,
      cache_read: 0,
      cache_write: 0,
    });
    await api.remove("org/model 1");
    const calls = fetcher.mock.calls as unknown as [string, RequestInit][];
    expect(calls.map(([path, init]) => `${init.method} ${path}`)).toEqual([
      "GET /api/v1/prices",
      "PUT /api/v1/prices/org%2Fmodel%201",
      "DELETE /api/v1/prices/org%2Fmodel%201",
    ]);
    expect(JSON.parse(calls[1][1].body as string)).toEqual({
      input: 1,
      output: 2,
      cache_read: 0,
      cache_write: 0,
    });
  });

  it("throws the daemon's error", async () => {
    const fetcher = vi.fn(async () => new Response(JSON.stringify({ error: "no" }), { status: 409 }));
    await expect(
      pricesApi(fetcher as unknown as typeof fetch).set("m", {
        input: 1,
        output: 1,
        cache_read: 0,
        cache_write: 0,
      }),
    ).rejects.toThrow("no");
  });
});
