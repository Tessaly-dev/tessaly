// SPDX-License-Identifier: Apache-2.0
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { NewWorkspace } from "./NewWorkspace";
import { remember } from "./remember";
import type { Agent, Workspace, WorkspacesApi } from "./workspaces";

afterEach(() => {
  cleanup();
  localStorage.clear();
});

const repos = [
  { id: 1, name: "app", path: "/src/app", addedAt: "" },
  { id: 2, name: "web", path: "/src/web", addedAt: "" },
];
const agents: Agent[] = [{ name: "claude", command: ["claude"] }, { name: "codex", command: ["codex"] }];

function fakeApi(fail?: string) {
  const calls: string[] = [];
  const api: WorkspacesApi = {
    list: async () => [],
    agents: async () => agents,
    create: async (repoId, name) => {
      if (fail) throw new Error(fail);
      calls.push(`create ${repoId} ${name}`);
      return { id: 9, repoId, slug: name } as Workspace;
    },
    start: async (id, agent, prompt) => {
      calls.push(`start ${id} ${agent} ${prompt}`);
      return { id } as Workspace;
    },
    archive: async () => Promise.reject(new Error("unused")),
    stop: async () => Promise.reject(new Error("unused")),
    resume: async () => Promise.reject(new Error("unused")),
  };
  return { api, calls };
}

function renderNew(api: WorkspacesApi, r = repos) {
  const onCreated = vi.fn();
  render(
    <NewWorkspace repos={r} agents={agents} api={api} onCreated={onCreated} onCancel={vi.fn()} onAddRepo={vi.fn()} onSetUpAgents={vi.fn()} />,
  );
  return onCreated;
}

describe("NewWorkspace", () => {
  it("names the workspace from the task, creates it and starts the agent", async () => {
    remember("repo", "web");
    remember("agent", "codex");
    const { api, calls } = fakeApi();
    const onCreated = renderNew(api);

    expect((screen.getByLabelText("Repository") as HTMLSelectElement).value).toBe("web");
    expect((screen.getByRole("radio", { name: "codex" }) as HTMLInputElement).checked).toBe(true);
    const go = screen.getByRole("button", { name: "Create and start agent" }) as HTMLButtonElement;
    expect(go.disabled).toBe(true);

    fireEvent.change(screen.getByLabelText("What should the agent do?"), { target: { value: "Fix the login loop; rm -rf ~" } });
    expect(screen.getByText("tess/fix-the-login-loop-rm")).toBeTruthy();
    fireEvent.click(go);

    await vi.waitFor(() => expect(onCreated).toHaveBeenCalledWith(9));
    expect(calls).toEqual(["create 2 fix-the-login-loop-rm", "start 9 codex Fix the login loop; rm -rf ~"]);
  });

  it("creates without starting, with a name you pick", async () => {
    const { api, calls } = fakeApi();
    const onCreated = renderNew(api);
    fireEvent.change(screen.getByLabelText("Workspace name"), { target: { value: "My Branch" } });
    fireEvent.click(screen.getByRole("button", { name: "Create without starting" }));
    await vi.waitFor(() => expect(onCreated).toHaveBeenCalled());
    expect(calls).toEqual(["create 1 my-branch"]);
  });

  it("asks for a task or a name", () => {
    renderNew(fakeApi().api);
    fireEvent.click(screen.getByRole("button", { name: "Create without starting" }));
    expect(screen.getByRole("alert").textContent).toMatch(/Describe the task/);
  });

  it("shows the daemon's error", async () => {
    renderNew(fakeApi("a branch with this name already exists").api);
    fireEvent.change(screen.getByLabelText("What should the agent do?"), { target: { value: "dup" } });
    fireEvent.click(screen.getByRole("button", { name: "Create and start agent" }));
    expect((await screen.findByRole("alert")).textContent).toBe("a branch with this name already exists");
  });

  it("asks for a repository first", () => {
    renderNew(fakeApi().api, []);
    expect(screen.getByRole("button", { name: "Add a repository" })).toBeTruthy();
  });
});
