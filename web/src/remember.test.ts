// SPDX-License-Identifier: Apache-2.0
import { afterEach, describe, expect, it } from "vitest";
import { pick, recall, remember } from "./remember";

afterEach(() => localStorage.clear());

describe("remember", () => {
  it("keeps a choice and gives it back", () => {
    expect(recall("agent")).toBeNull();
    remember("agent", "codex");
    expect(recall("agent")).toBe("codex");
  });

  it("picks the remembered item, or the first when it is gone", () => {
    const items = [{ name: "claude" }, { name: "codex" }];
    expect(pick(items, "agent")?.name).toBe("claude");
    remember("agent", "codex");
    expect(pick(items, "agent")?.name).toBe("codex");
    remember("agent", "removed");
    expect(pick(items, "agent")?.name).toBe("claude");
    expect(pick([], "agent")).toBeUndefined();
  });
});
