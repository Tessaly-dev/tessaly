// SPDX-License-Identifier: Apache-2.0
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { Activity } from "./Activity";
import { label, mergeEntries, type Checkpoint, type Entry } from "./activityApi";

const entries: Entry[] = [
  { id: 3, workspaceId: 1, at: "2026-12-01T10:02:00Z", kind: "checkpoint.taken", summary: "Checkpoint 2: 1 file changed (+1 −0)", data: { checkpoint: "2" } },
  { id: 2, workspaceId: 1, at: "2026-12-01T10:01:00Z", kind: "agent.started", summary: "Started claude", data: { agent: "claude", prompt: "fix the login" } },
  { id: 1, workspaceId: 1, at: "2026-12-01T10:00:00Z", kind: "workspace.created", summary: "Created branch tess/a in app" },
];

afterEach(cleanup);

const saved: Checkpoint = { id: 3, workspaceId: 1, at: "", reason: "before restore", commit: "c", files: 0, added: 0, removed: 0, changes: "" };

describe("Activity", () => {
  it("lists events newest first with labels", async () => {
    render(<Activity workspaceId={1} running={false} load={async () => entries} />);
    expect(await screen.findByText("Workspace created")).toBeTruthy();
    const items = screen.getAllByRole("listitem");
    expect(items[0].textContent).toContain("Checkpoint");
    expect(items[1].textContent).toContain("fix the login");
  });

  it("asks before it restores, then offers undo", async () => {
    const restore = vi.fn(async () => saved);
    const onChange = vi.fn();
    render(<Activity workspaceId={1} running={false} load={async () => entries} restore={restore} onChange={onChange} />);
    fireEvent.click(await screen.findByRole("button", { name: "Restore" }));
    expect(restore).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Restore files" }));
    await waitFor(() => expect(restore).toHaveBeenCalledWith(1, 2));
    expect(onChange).toHaveBeenCalled();
    expect((await screen.findByRole("status")).textContent).toContain("Checkpoint 3 holds the files from before");
    fireEvent.click(screen.getByRole("button", { name: "Undo restore" }));
    await waitFor(() => expect(restore).toHaveBeenLastCalledWith(1, 3));
  });

  it("blocks restore while the agent runs", async () => {
    render(<Activity workspaceId={1} running={true} load={async () => entries} />);
    const button = await screen.findByRole("button", { name: "Restore" });
    expect((button as HTMLButtonElement).disabled).toBe(true);
  });

  it("shows a load error", async () => {
    render(<Activity workspaceId={1} running={false} load={async () => Promise.reject(new Error("boom"))} />);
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
