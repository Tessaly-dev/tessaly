// SPDX-License-Identifier: Apache-2.0
import { afterEach, describe, expect, it } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import { CheckDot, checkStatus } from "./CheckDot";
import type { ChecksSummary, Workspace } from "./workspaces";

afterEach(cleanup);

function ws(checks?: Partial<ChecksSummary>, over: Partial<Workspace> = {}): Workspace {
  return {
    id: 1,
    repoId: 1,
    slug: "w",
    branch: "tess/w",
    base: "",
    path: "",
    state: "exited",
    createdAt: "",
    prUrl: "https://github.com/acme/demo/pull/1",
    checks: checks && { updatedAt: "", prState: "open", ...checks },
    ...over,
  };
}

describe("checkStatus", () => {
  it("reads each state of an open pull request", () => {
    expect(checkStatus(ws({ state: "pass" }))).toEqual({ state: "pass", label: "Checks passed" });
    expect(checkStatus(ws({ state: "fail" }))).toEqual({ state: "fail", label: "Checks failing" });
    expect(checkStatus(ws({ state: "pending" }))).toEqual({ state: "pending", label: "Checks running" });
  });

  it("says when the last update failed", () => {
    expect(checkStatus(ws({ state: "fail", error: "gh: rate limit" }))?.label).toBe("Checks failing, last update failed");
  });

  it("shows nothing without an open pull request with checks", () => {
    expect(checkStatus(ws(undefined))).toBeNull();
    expect(checkStatus(ws({ state: "none" }))).toBeNull();
    expect(checkStatus(ws({ error: "gh is not installed" }))).toBeNull();
    expect(checkStatus(ws({ state: "pass", prState: "merged" }))).toBeNull();
    expect(checkStatus(ws({ state: "fail", prState: "closed" }))).toBeNull();
    expect(checkStatus(ws({ state: "pass" }, { prUrl: undefined }))).toBeNull();
    expect(checkStatus(ws({ state: "pass" }, { state: "archived" }))).toBeNull();
  });

  it("treats a missing pull request state as open", () => {
    expect(checkStatus(ws({ state: "pass", prState: undefined }))?.state).toBe("pass");
  });
});

describe("CheckDot", () => {
  it("renders a labelled icon", () => {
    render(<CheckDot ws={ws({ state: "fail" })} />);
    const dot = screen.getByRole("img", { name: "Checks failing" });
    expect(dot.className).toBe("ci ci-fail");
    expect(dot.getAttribute("title")).toBe("Checks failing");
  });

  it("renders nothing when there is no status", () => {
    const { container } = render(<CheckDot ws={ws(undefined)} />);
    expect(container.innerHTML).toBe("");
  });
});
