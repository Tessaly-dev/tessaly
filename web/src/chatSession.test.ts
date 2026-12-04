// SPDX-License-Identifier: Apache-2.0
import { describe, expect, it } from "vitest";
import { apply, chatApi, chatUrl, emptyChat, lineDiff, matchCommands, type Item } from "./chatSession";

const item = (id: string, text: string): Item => ({ id, kind: "agent", time: "", text });

describe("apply", () => {
  it("adds, replaces and appends items, and sets the state", () => {
    let c = apply(emptyChat, JSON.stringify({ type: "item", item: item("a", "Hel") }));
    c = apply(c, JSON.stringify({ type: "append", id: "a", text: "lo" }));
    c = apply(c, JSON.stringify({ type: "item", item: item("b", "two") }));
    c = apply(c, JSON.stringify({ type: "item", item: { ...item("a", "Hello!") } }));
    c = apply(c, JSON.stringify({ type: "state", state: { running: true, ready: true, working: true } }));
    expect(c.items.map((i) => `${i.id}:${i.text}`)).toEqual(["a:Hello!", "b:two"]);
    expect(c.state.working).toBe(true);
  });

  it("ignores what it does not understand", () => {
    for (const raw of ["not json", "null", '{"type":"html","html":"<b>"}', '{"type":"append","id":"x","text":"y"}', '{"type":"item"}']) {
      expect(apply(emptyChat, raw)).toBe(emptyChat);
    }
  });
});

describe("lineDiff", () => {
  it("keeps common lines and marks the changes", () => {
    expect(lineDiff("a\nb\nc\n", "a\nB\nc\n")).toEqual([
      { sign: " ", text: "a" },
      { sign: "-", text: "b" },
      { sign: "+", text: "B" },
      { sign: " ", text: "c" },
    ]);
    expect(lineDiff("", "new\n")).toEqual([{ sign: "+", text: "new" }]);
  });

  it("skips the comparison for very long texts", () => {
    const big = Array.from({ length: 600 }, (_, i) => `line ${i}`).join("\n");
    const out = lineDiff(big, big);
    expect(out.length).toBe(1200);
  });
});

describe("matchCommands", () => {
  const cmds = [{ name: "review" }, { name: "test" }, { name: "pr-review" }, { name: "plan" }];

  it("offers commands only while you type one word after a slash", () => {
    expect(matchCommands(cmds, "/").map((c) => c.name)).toEqual(["review", "test", "pr-review", "plan"]);
    expect(matchCommands(cmds, "/rev").map((c) => c.name)).toEqual(["review", "pr-review"]);
    expect(matchCommands(cmds, "/REV").map((c) => c.name)).toEqual(["review", "pr-review"]);
    for (const text of ["", "review", "/review ", "/review this", "a /review", "/nope"]) {
      expect(matchCommands(cmds, text)).toEqual([]);
    }
    expect(matchCommands(undefined, "/")).toEqual([]);
  });

  it("shows at most eight", () => {
    const many = Array.from({ length: 20 }, (_, i) => ({ name: `c${i}` }));
    expect(matchCommands(many, "/").length).toBe(8);
  });
});

describe("chatApi", () => {
  it("posts to the right routes, and sends always allow to its own route", async () => {
    const seen: string[] = [];
    const fetcher = (async (url: string, init?: RequestInit) => {
      seen.push(`${init?.method} ${url} ${init?.body ?? ""}`);
      return new Response(null, { status: 204 });
    }) as unknown as typeof fetch;
    const api = chatApi(fetcher);
    await api.send(3, "hi");
    await api.answer(3, "ask-1", { id: "yes", name: "Allow once", kind: "allow_once" });
    await api.answer(3, "ask-1", { id: "always", name: "Always", kind: "allow_always" });
    await api.cancel(3);
    await api.mode(3, "auto");
    await api.model(3, "large");
    expect(seen).toEqual([
      'POST /api/v1/workspaces/3/chat/messages {"text":"hi"}',
      'POST /api/v1/workspaces/3/chat/answer {"ask":"ask-1","option":"yes"}',
      'POST /api/v1/workspaces/3/chat/answer-always {"ask":"ask-1","option":"always"}',
      "POST /api/v1/workspaces/3/chat/cancel ",
      'POST /api/v1/workspaces/3/chat/mode {"id":"auto"}',
      'POST /api/v1/workspaces/3/chat/model {"id":"large"}',
    ]);
  });

  it("throws the daemon's error", async () => {
    const fetcher = (async () =>
      new Response(JSON.stringify({ error: "the agent is still working" }), { status: 409 })) as unknown as typeof fetch;
    await expect(chatApi(fetcher).send(1, "x")).rejects.toThrow("the agent is still working");
  });

  it("builds the socket address on this origin", () => {
    expect(chatUrl(7, { protocol: "https:", host: "tess.example" } as Location)).toBe("wss://tess.example/api/v1/workspaces/7/chat");
  });
});
