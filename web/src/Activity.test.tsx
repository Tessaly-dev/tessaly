// SPDX-License-Identifier: Apache-2.0
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Activity } from "./Activity";
import { label, mergeEntries, type Entry } from "./activityApi";

afterEach(cleanup);

const entries: Entry[] = [
  { id: 3, workspaceId: 1, at: "2026-12-01T10:02:00Z", kind: "pr.opened", summary: "Opened a pull request: Fix login", data: { url: "https://github.com/a/b/pull/1" } },
  { id: 2, workspaceId: 1, at: "2026-12-01T10:01:00Z", kind: "agent.started", summary: "Started claude", data: { agent: "claude", prompt: "fix the login" } },
  { id: 1, workspaceId: 1, at: "2026-12-01T10:00:00Z", kind: "workspace.created", summary: "Created branch tess/a in app" },
];

describe("Activity", () => {
  it("lists events newest first with labels", async () => {
    render(<Activity workspaceId={1} load={async () => entries} />);
    expect(await screen.findByText("Workspace created")).toBeTruthy();
    const items = screen.getAllByRole("listitem");
    expect(items[0].textContent).toContain("Pull request opened");
    expect(items[1].textContent).toContain("fix the login");
    const link = screen.getByRole("link", { name: "Open" });
    expect(link.getAttribute("rel")).toBe("noreferrer noopener");
  });

  it("pages back with Show older", async () => {
    const full = Array.from({ length: 100 }, (_, i): Entry => ({ id: 200 - i, workspaceId: 1, at: "2026-12-01T10:00:00Z", kind: "agent.waiting", summary: "quiet" }));
    const load = vi.fn(async (_id: number, before?: number) => (before ? [entries[2]] : full));
    render(<Activity workspaceId={1} load={load} />);
    fireEvent.click(await screen.findByRole("button", { name: "Show older" }));
    await waitFor(() => expect(load).toHaveBeenCalledWith(1, 101));
    expect(await screen.findByText("Workspace created")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Show older" })).toBeNull();
  });

  it("shows a load error", async () => {
    render(<Activity workspaceId={1} load={async () => Promise.reject(new Error("boom"))} />);
    expect((await screen.findByRole("alert")).textContent).toBe("boom");
  });
});

describe("activity helpers", () => {
  it("merges without repeats, newest first", () => {
    const got = mergeEntries([entries[1], entries[2]], [entries[0], entries[1]]);
    expect(got.map((e) => e.id)).toEqual([3, 2, 1]);
  });

  it("falls back to the kind for unknown events", () => {
    expect(label("agent.started")).toBe("Agent started");
    expect(label("new.kind")).toBe("new.kind");
  });
});
