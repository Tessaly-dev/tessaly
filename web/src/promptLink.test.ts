// SPDX-License-Identifier: Apache-2.0
import { describe, expect, it } from "vitest";
import { maxTask, readDraft, withoutDraft } from "./promptLink";

describe("readDraft", () => {
  it("returns null for an address with no prompt link", () => {
    expect(readDraft("")).toBeNull();
    expect(readDraft("?workspace=3")).toBeNull();
    expect(readDraft("?agent=claude")).toBeNull();
  });

  it("reads the task, repository, agent and base branch", () => {
    expect(readDraft("?task=Fix+the+login+loop%0AAdd+a+test&repo=app&agent=claude&base=release/1.2")).toEqual({
      task: "Fix the login loop\nAdd a test",
      repo: "app",
      agent: "claude",
      base: "release/1.2",
    });
  });

  it("drafts with only a repository", () => {
    expect(readDraft("?repo=app")).toEqual({ task: "", repo: "app" });
  });

  it("takes out control and direction characters but keeps new lines and tabs", () => {
    const d = readDraft("?task=" + encodeURIComponent("a\u0000b\u001bc\td\r\ne‮f⁦g"));
    expect(d?.task).toBe("abc\td\nefg");
  });

  it("cuts a long task", () => {
    expect(readDraft("?task=" + "a".repeat(maxTask + 50))?.task).toHaveLength(maxTask);
  });

  it("drops names that do not look like names", () => {
    const d = readDraft("?task=x&repo=" + encodeURIComponent("<b>app</b>") + "&agent=a%20b&base=" + "b".repeat(201));
    expect(d).toEqual({ task: "x" });
  });
});

describe("withoutDraft", () => {
  it("removes the prompt link keys and keeps the rest", () => {
    expect(withoutDraft("/", "?task=x&repo=app&agent=c&base=main", "")).toBe("/");
    expect(withoutDraft("/", "?task=x&other=1", "#top")).toBe("/?other=1#top");
  });
});
