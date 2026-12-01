// SPDX-License-Identifier: Apache-2.0
import { describe, expect, it } from "vitest";
import { agentsApi, fromLines, toLines } from "./agentsApi";

describe("agentsApi", () => {
  it("sends each call to the right route", async () => {
    const seen: { url: string; init?: RequestInit }[] = [];
    const fetcher = (async (url: string, init?: RequestInit) => {
      seen.push({ url, init });
      return new Response(init?.method === "DELETE" ? null : "[]", { status: init?.method === "DELETE" ? 204 : 200 });
    }) as typeof fetch;
    const api = agentsApi(fetcher);
    await api.list();
    await api.presets();
    await api.add({ name: "claude", command: ["claude", "{prompt}"], resume: [], chat: false });
    await api.update({ name: "my agent/..", command: ["x"], resume: [], chat: true });
    await api.remove("claude");
    expect(seen.map((s) => `${s.init?.method} ${s.url}`)).toEqual([
      "GET /api/v1/agents",
      "GET /api/v1/agents/presets",
      "POST /api/v1/agents",
      "PUT /api/v1/agents/my%20agent%2F..",
      "DELETE /api/v1/agents/claude",
    ]);
    expect(seen[2].init?.body).toBe('{"name":"claude","command":["claude","{prompt}"],"resume":[],"chat":false}');
    expect(seen[3].init?.body).toBe('{"command":["x"],"resume":[],"chat":true}');
  });

  it("throws the daemon's error", async () => {
    const fetcher = (async () =>
      new Response(JSON.stringify({ error: "cannot find the program" }), { status: 400 })) as unknown as typeof fetch;
    await expect(agentsApi(fetcher).add({ name: "x", command: ["x"], resume: [], chat: false })).rejects.toThrow(
      "cannot find the program",
    );
  });
});

describe("argument lines", () => {
  it("keeps each line as one argument, spaces inside included", () => {
    expect(fromLines("aider\n --message \n\nfix the bug; rm -rf ~\n")).toEqual([
      "aider",
      "--message",
      "fix the bug; rm -rf ~",
    ]);
    expect(toLines(["claude", "{prompt}"])).toBe("claude\n{prompt}");
    expect(toLines(undefined)).toBe("");
  });
});
