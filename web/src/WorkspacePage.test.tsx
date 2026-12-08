// SPDX-License-Identifier: Apache-2.0
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { useState } from "react";
import { WorkspacePage } from "./WorkspacePage";
import type { PermissionsApi } from "./permissionsApi";
import type { WorkspaceTab } from "./attention";
import type { Agent, Workspace, WorkspacesApi } from "./workspaces";

// xterm.js needs a real browser. Its socket logic is tested in terminalSession.test.ts.
vi.mock("./Terminal", () => ({ Terminal: () => null }));
vi.mock("./diff", async (real) => ({ ...(await real<typeof import("./diff")>()), fetchDiff: async () => ({ patch: "", truncated: false }) }));

afterEach(() => {
  cleanup();
  localStorage.clear();
});

const agents: Agent[] = [{ name: "aider", command: ["aider"], resume: ["aider", "--restore"] }];

function ws(over: Partial<Workspace> = {}): Workspace {
  return { id: 7, repoId: 1, slug: "fix-login", branch: "tess/fix-login", base: "main", path: "/wt/fix-login", state: "ready", createdAt: "", ...over };
}

// Harness keeps the workspace and tab in state, as App does.
function Harness({ start, api }: { start: Workspace; api: (set: (w: Workspace) => void) => WorkspacesApi }) {
  const [w, setW] = useState(start);
  const [tab, setTab] = useState<WorkspaceTab>("agent");
  const onHome = vi.fn();
  return (
    <WorkspacePage ws={w} repo="app" agents={agents} api={api(setW)} refresh={async () => undefined} tab={tab} onTab={setTab} onHome={onHome} />
  );
}

function fakeApi(over: Partial<Record<keyof WorkspacesApi, (w: Workspace) => Partial<Workspace>>> = {}) {
  return (set: (w: Workspace) => void): WorkspacesApi => {
    let cur = ws();
    const change = (id: number, o: Partial<Workspace>) => {
      cur = { ...cur, id, ...o };
      set(cur);
      return cur;
    };
    return {
      list: async () => [cur],
      create: async () => cur,
      agents: async () => agents,
      archive: async (id) => change(id, { state: "archived" }),
      start: async (id) => change(id, { state: "running", agent: "aider" }),
      stop: async (id) => change(id, { state: "exited", exitCode: -1, ended: "stopped" }),
      resume: async (id) => change(id, { state: "running", ended: undefined }),
      ...Object.fromEntries(Object.entries(over).map(([k, f]) => [k, async (id: number) => change(id, f(cur))])),
    };
  };
}

describe("WorkspacePage", () => {
  it("changes the workspace's permission mode, checking a passkey for full access", async () => {
    const setWorkspace = vi.fn(async (id: number, mode: string) => ws({ id, permissionMode: mode }));
    const permissions = { setWorkspace } as unknown as PermissionsApi;
    const confirm = vi.fn(async () => {});
    const refresh = vi.fn(async () => undefined);
    const props = { repo: "app", agents, api: fakeApi()(vi.fn()), refresh, tab: "agent" as const, onTab: vi.fn(), onHome: vi.fn(), confirm, permissions };
    const { rerender } = render(<WorkspacePage ws={ws({ permissionMode: "supervised" })} {...props} />);
    const select = screen.getByLabelText("Permission mode") as HTMLSelectElement;
    expect(select.value).toBe("supervised");

    fireEvent.change(select, { target: { value: "auto-edit" } });
    await waitFor(() => expect(setWorkspace).toHaveBeenCalledWith(7, "auto-edit"));
    expect(confirm).not.toHaveBeenCalled();

    fireEvent.change(select, { target: { value: "full" } });
    await waitFor(() => expect(setWorkspace).toHaveBeenCalledWith(7, "full"));
    expect(confirm).toHaveBeenCalledOnce();

    rerender(<WorkspacePage ws={ws({ permissionMode: "full", state: "running", agent: "aider" })} {...props} />);
    expect(screen.getByText("A terminal agent follows a change from its next start.")).toBeTruthy();
  });

  it("does not turn on full access when the passkey check fails", async () => {
    const setWorkspace = vi.fn();
    const permissions = { setWorkspace } as unknown as PermissionsApi;
    const confirm = vi.fn(async () => Promise.reject(new Error("No passkey was chosen.")));
    render(
      <WorkspacePage ws={ws()} repo="app" agents={agents} api={fakeApi()(vi.fn())} refresh={async () => undefined} tab="agent" onTab={vi.fn()} onHome={vi.fn()} confirm={confirm} permissions={permissions} />,
    );
    fireEvent.change(screen.getByLabelText("Permission mode"), { target: { value: "full" } });
    expect((await screen.findByRole("alert")).textContent).toBe("No passkey was chosen.");
    expect(setWorkspace).not.toHaveBeenCalled();
  });

  it("shows the workspace, starts and stops its agent", async () => {
    render(<Harness start={ws()} api={fakeApi()} />);
    expect(screen.getByRole("heading", { level: 1, name: "Fix login" })).toBeTruthy();
    expect(screen.getByText("Not started")).toBeTruthy();
    expect(screen.getByText("/wt/fix-login")).toBeTruthy();

    fireEvent.change(screen.getByLabelText("What should the agent do?"), { target: { value: "fix it" } });
    fireEvent.click(screen.getByRole("button", { name: "Start agent" }));
    expect(await screen.findByText("Working", { selector: ".chip" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Archive fix-login" })).toBeNull();
    expect(screen.getByLabelText("Message to aider")).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "Stop agent" }));
    expect(await screen.findByText("Ready to review", { selector: ".chip" })).toBeTruthy();
    expect(screen.getByText("Stopped by you")).toBeTruthy();
  });

  it("switches tabs and points back to the agent from Changes", async () => {
    render(<Harness start={ws({ state: "exited", exitCode: 0, agent: "aider" })} api={fakeApi()} />);
    fireEvent.click(screen.getByRole("tab", { name: "Changes" }));
    expect(screen.getByRole("tab", { name: "Changes" }).getAttribute("aria-selected")).toBe("true");
    expect(await screen.findByText("No changes yet.")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Ask the agent for changes" }));
    expect(screen.getByLabelText("What should the agent do next?")).toBeTruthy();

    fireEvent.click(screen.getByRole("tab", { name: "Pull request" }));
    expect(screen.getByRole("button", { name: "Open pull request" })).toBeTruthy();
  });

  it("resumes a run tess cut off", async () => {
    render(<Harness start={ws({ state: "exited", ended: "interrupted", exitCode: -1, agent: "aider" })} api={fakeApi()} />);
    fireEvent.click(screen.getByRole("button", { name: "Resume" }));
    expect(await screen.findByText("Working", { selector: ".chip" })).toBeTruthy();
  });

  it("shows the daemon's error", async () => {
    const api = () => ({ ...fakeApi()(() => undefined), archive: async () => Promise.reject(new Error("busy")) });
    render(<Harness start={ws()} api={api} />);
    fireEvent.click(screen.getByRole("button", { name: "Archive fix-login" }));
    expect((await screen.findByRole("alert")).textContent).toBe("busy");
  });
});
