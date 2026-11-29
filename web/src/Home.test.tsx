// SPDX-License-Identifier: Apache-2.0
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { Home, needsYou, type HomeMode } from "./Home";
import type { Agent, Workspace, WorkspacesApi } from "./workspaces";

afterEach(cleanup);

const repos = [
  { id: 1, name: "app", path: "/src/app", addedAt: "" },
  { id: 2, name: "web", path: "/src/web", addedAt: "" },
];

const agents: Agent[] = [
  { name: "aider", command: ["aider", "{prompt}"], resume: ["aider", "--restore-chat-history"] },
  { name: "plain", command: ["plain"] },
];

function ws(over: Partial<Workspace>): Workspace {
  return { id: 1, repoId: 1, slug: "w", branch: "tess/w", base: "", path: "", state: "ready", createdAt: "", ...over };
}

function api(over: Partial<WorkspacesApi> = {}): WorkspacesApi {
  const unused = async () => Promise.reject(new Error("unused"));
  return { list: unused, create: unused, archive: unused, agents: unused, start: unused, stop: unused, resume: unused, ...over };
}

function renderHome(list: Workspace[] | null, over: { mode?: HomeMode; api?: WorkspacesApi; agents?: Agent[]; repos?: typeof repos } = {}) {
  const props = {
    onOpen: vi.fn(),
    onMode: vi.fn(),
    onNew: vi.fn(),
    onAddRepo: vi.fn(),
    onSetUpAgents: vi.fn(),
    refresh: vi.fn(async () => undefined),
  };
  render(
    <Home
      list={list}
      repos={over.repos ?? repos}
      agents={over.agents ?? agents}
      api={over.api ?? api()}
      mode={over.mode ?? "list"}
      {...props}
    />,
  );
  return props;
}

describe("Home", () => {
  const list = [
    ws({ id: 1, slug: "busy", state: "running", agent: "aider" }),
    ws({ id: 2, slug: "done", state: "exited", exitCode: 0, ended: "exited" }),
    ws({ id: 3, slug: "asks", state: "running", waiting: true, repoId: 2, branch: "tess/asks" }),
    ws({ id: 4, slug: "broke", state: "exited", exitCode: 1, ended: "exited" }),
    ws({ id: 5, slug: "old", state: "archived" }),
    ws({ id: 6, slug: "fresh" }),
  ];

  it("groups work by what needs you, most urgent first", () => {
    renderHome(list);
    expect(screen.getByRole("heading", { level: 1, name: "Needs you" })).toBeTruthy();
    expect(screen.getByText("3 need you. 1 working.")).toBeTruthy();
    // The tiles count each stage that matters.
    const tiles = [...document.querySelectorAll(".stat")].map((t) => t.textContent);
    expect(tiles).toEqual(["Waiting for you1", "Ready to review1", "Working1", "Failed1"]);
    const titles = screen.getAllByRole("heading", { level: 2 }).map((h) => h.textContent);
    expect(titles).toEqual(["Waiting for your reply 1", "Ready to review 1", "Failed 1", "Working 1", "Not started 1"]);
    const input = screen.getByRole("region", { name: /Waiting for your reply/ });
    expect(within(input).getByText(/web/)).toBeTruthy();
    expect(within(input).getByText("Quiet for a few seconds, probably waiting for your reply")).toBeTruthy();
    expect(screen.getByText("Exited with code 1")).toBeTruthy();
    expect(screen.queryByText("Old")).toBeNull();
  });

  it("gives each row the action that moves it on", () => {
    const props = renderHome(list);
    fireEvent.click(screen.getByRole("button", { name: "Reply: asks" }));
    expect(props.onOpen).toHaveBeenLastCalledWith(3, "agent");
    fireEvent.click(screen.getByRole("button", { name: "Review changes: done" }));
    expect(props.onOpen).toHaveBeenLastCalledWith(2, "changes");
    expect(screen.getByRole("button", { name: "See output: broke" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Watch: busy" })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Start agent: fresh" }));
    expect(props.onOpen).toHaveBeenLastCalledWith(6, "agent");
    // The title opens the workspace too.
    fireEvent.click(screen.getByRole("button", { name: "Done" }));
    expect(props.onOpen).toHaveBeenLastCalledWith(2, "changes");
  });

  it("shows the checks of an open pull request on its row", () => {
    renderHome([
      ws({
        id: 7,
        slug: "shipped",
        state: "exited",
        exitCode: 0,
        prUrl: "https://github.com/a/b/pull/1",
        checks: { state: "fail", prState: "open", updatedAt: "" },
      }),
      ws({
        id: 8,
        slug: "merged",
        state: "exited",
        exitCode: 0,
        prUrl: "https://github.com/a/b/pull/2",
        checks: { state: "pass", prState: "merged", updatedAt: "" },
      }),
    ]);
    const rows = screen.getAllByRole("listitem");
    expect(within(rows[0]).getByRole("img", { name: "Checks failing" })).toBeTruthy();
    expect(within(rows[1]).queryByRole("img")).toBeNull();
  });

  it("switches to the board", () => {
    const props = renderHome(list, { mode: "board" });
    expect(screen.getByRole("heading", { level: 1, name: "All work" })).toBeTruthy();
    expect(screen.getByRole("region", { name: "Archived" })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "List" }));
    expect(props.onMode).toHaveBeenCalledWith("list");
  });

  it("shows the setup steps before the first workspace", () => {
    const props = renderHome([], { agents: [], repos: [] });
    expect(screen.getByRole("heading", { name: "Welcome to Tessaly" })).toBeTruthy();
    expect(screen.getByText("0 of 3 done")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Set up agents" }));
    expect(props.onSetUpAgents).toHaveBeenCalled();
    expect((screen.getByRole("button", { name: "New workspace" }) as HTMLButtonElement).disabled).toBe(true);
    cleanup();

    const next = renderHome([]);
    expect(screen.getByText("2 of 3 done")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "New workspace" }));
    expect(next.onNew).toHaveBeenCalled();
  });

  it("offers Resume for a run tess cut off, when its agent can resume", async () => {
    const resume = vi.fn(async () => ws({ id: 1, state: "running" }));
    const props = renderHome(
      [
        ws({ id: 1, slug: "cut", state: "exited", ended: "interrupted", exitCode: -1, agent: "aider" }),
        ws({ id: 2, slug: "cut-plain", state: "exited", ended: "interrupted", exitCode: -1, agent: "plain" }),
      ],
      { api: api({ resume }) },
    );
    expect(screen.getAllByText("Cut off when tess stopped")).toHaveLength(2);
    expect(screen.queryByRole("button", { name: "Resume cut-plain" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Resume cut" }));
    await vi.waitFor(() => expect(props.onOpen).toHaveBeenCalledWith(1, "agent"));
    expect(resume).toHaveBeenCalledWith(1);
    expect(props.refresh).toHaveBeenCalled();
  });

  it("counts what needs you", () => {
    expect(needsYou(list)).toBe(3);
    expect(needsYou([])).toBe(0);
  });
});
