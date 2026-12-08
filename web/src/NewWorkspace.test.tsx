// SPDX-License-Identifier: Apache-2.0
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { IssuesApi } from "./issuesApi";
import type { PermissionsApi } from "./permissionsApi";
import { NewWorkspace } from "./NewWorkspace";
import type { Draft } from "./promptLink";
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
    create: async (repoId, name, from) => {
      if (fail) throw new Error(fail);
      calls.push(`create ${repoId} ${name}${from ? ` from ${JSON.stringify(from)}` : ""}`);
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

const permissions: PermissionsApi = {
  getDefault: async () => "auto-edit",
  setDefault: async () => Promise.reject(new Error("unused")),
  setWorkspace: async () => Promise.reject(new Error("unused")),
};

function renderNew(api: WorkspacesApi, r = repos, confirm?: () => Promise<void>) {
  const onCreated = vi.fn();
  render(
    <NewWorkspace
      repos={r}
      agents={agents}
      api={api}
      onCreated={onCreated}
      onCancel={vi.fn()}
      onAddRepo={vi.fn()}
      onSetUpAgents={vi.fn()}
      permissions={permissions}
      confirm={confirm}
    />,
  );
  return onCreated;
}

describe("NewWorkspace", () => {
  it("starts in the default permission mode, or in the one you pick after a passkey check for full access", async () => {
    const { api, calls } = fakeApi();
    const confirm = vi.fn(async () => {});
    renderNew(api, repos, confirm);
    const select = screen.getByLabelText("Permissions") as HTMLSelectElement;
    await waitFor(() => expect(screen.getByRole("option", { name: "Default (Auto-accept edits)" })).toBeTruthy());
    expect(select.value).toBe("");

    fireEvent.change(screen.getByLabelText("Workspace name"), { target: { value: "one" } });
    fireEvent.click(screen.getByRole("button", { name: "Create without starting" }));
    await waitFor(() => expect(calls).toEqual(["create 1 one"]));
    expect(confirm).not.toHaveBeenCalled();

    fireEvent.change(select, { target: { value: "full" } });
    expect(screen.getByText(/does anything without asking/)).toBeTruthy();
    fireEvent.change(screen.getByLabelText("Workspace name"), { target: { value: "two" } });
    fireEvent.click(screen.getByRole("button", { name: "Create without starting" }));
    await waitFor(() => expect(calls).toEqual(["create 1 one", 'create 1 two from {"permissionMode":"full"}']));
    expect(confirm).toHaveBeenCalledOnce();
  });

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

  it("starts from a base branch you pick, and resets it for another repository", async () => {
    const branches = vi.fn(async (repoId: number) =>
      repoId === 1
        ? { current: "main", branches: [{ name: "main" }, { name: "origin/release", remote: true }] }
        : { current: "", branches: [{ name: "trunk" }] },
    );
    const { api, calls } = fakeApi();
    const onCreated = vi.fn();
    render(
      <NewWorkspace
        repos={repos}
        agents={agents}
        api={api}
        onCreated={onCreated}
        onCancel={vi.fn()}
        onAddRepo={vi.fn()}
        onSetUpAgents={vi.fn()}
        branches={branches}
      />,
    );
    const select = screen.getByLabelText("Base branch") as HTMLSelectElement;
    await screen.findByRole("option", { name: "origin/release" });
    expect(screen.getByRole("option", { name: "Current branch (main)" })).toBeTruthy();
    fireEvent.change(select, { target: { value: "origin/release" } });
    expect(screen.getByText("origin/release", { selector: "code" })).toBeTruthy();

    // Another repository has other branches, so the choice starts over.
    fireEvent.change(screen.getByLabelText("Repository"), { target: { value: "web" } });
    await screen.findByRole("option", { name: "trunk" });
    expect(select.value).toBe("");
    expect(screen.getByRole("option", { name: "Current commit (HEAD)" })).toBeTruthy();
    fireEvent.change(select, { target: { value: "trunk" } });

    fireEvent.change(screen.getByLabelText("Workspace name"), { target: { value: "hotfix" } });
    fireEvent.click(screen.getByRole("button", { name: "Create without starting" }));
    await vi.waitFor(() => expect(onCreated).toHaveBeenCalled());
    expect(calls).toEqual(['create 2 hotfix from {"base":"trunk"}']);
  });

  it("starts from an open pull request and names the workspace after it", async () => {
    const pulls = vi.fn(async () => [
      { number: 3, title: "Fix the login loop now please", url: "https://github.com/acme/app/pull/3", headBranch: "fix-login", headSha: "a".repeat(40) },
      { number: 4, title: "From a fork", url: "https://github.com/acme/app/pull/4", headBranch: "main", headSha: "b".repeat(40), fork: true },
    ]);
    const { api, calls } = fakeApi();
    const onCreated = vi.fn();
    render(
      <NewWorkspace
        repos={repos}
        agents={agents}
        api={api}
        onCreated={onCreated}
        onCancel={vi.fn()}
        onAddRepo={vi.fn()}
        onSetUpAgents={vi.fn()}
        branches={async () => ({ current: "main", branches: [] })}
        pulls={pulls}
      />,
    );
    fireEvent.click(screen.getByRole("button", { name: "Start from a pull request" }));
    fireEvent.click(await screen.findByRole("button", { name: /#4 From a fork/ }));
    expect(screen.getByText(/comes from a fork/)).toBeTruthy();
    expect(screen.getByText(/setup does not run on its own/)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Clear" }));
    expect(screen.getByLabelText("Base branch")).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "Start from a pull request" }));
    fireEvent.click(await screen.findByRole("button", { name: /#3 Fix the login/ }));
    expect(screen.getByRole("link", { name: "#3" }).getAttribute("href")).toBe("https://github.com/acme/app/pull/3");
    expect(screen.getByText("fix-login", { selector: "code" })).toBeTruthy();
    expect(screen.queryByLabelText("Base branch")).toBeNull();
    expect((screen.getByLabelText("Workspace name") as HTMLInputElement).value).toBe("pr-3-fix-the-login-loop");

    fireEvent.click(screen.getByRole("button", { name: "Create without starting" }));
    await vi.waitFor(() => expect(onCreated).toHaveBeenCalled());
    expect(calls).toEqual(['create 1 pr-3-fix-the-login-loop from {"pr":3}']);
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

const off = { enabled: false, team: "", hasKey: false };
const noLinear = {
  linear: async () => off,
  setLinear: async () => off,
  setLinearKey: async () => off,
  removeLinearKey: async () => off,
};

describe("NewWorkspace issues", () => {
  it("fills the task and name from an issue, and starts the agent with the issue prompt", async () => {
    remember("repo", "web");
    const { api, calls } = fakeApi();
    const asked: string[] = [];
    const issues: IssuesApi = {
      ...noLinear,
      list: async (source, repoId, q) => {
        asked.push(`list ${source} ${repoId} ${q}`);
        return [{ ref: "12", label: "#12", title: "Fix the login loop now please", url: "https://github.com/a/b/issues/12" }];
      },
      get: async (source, repoId, ref) => {
        asked.push(`get ${source} ${repoId} ${ref}`);
        return { ref, label: "#12", title: "Fix the login loop now please", url: "https://github.com/a/b/issues/12", prompt: "PROMPT" };
      },
    };
    render(
      <NewWorkspace repos={repos} agents={agents} api={api} issues={issues} onCreated={vi.fn()} onCancel={vi.fn()} onAddRepo={vi.fn()} onSetUpAgents={vi.fn()} />,
    );

    fireEvent.click(screen.getByRole("button", { name: "Start from an issue" }));
    fireEvent.change(await screen.findByLabelText("Search issues"), { target: { value: "login" } });
    fireEvent.keyDown(screen.getByLabelText("Search issues"), { key: "Enter" });
    await waitFor(() => expect(asked).toContain("list github 2 login"));
    fireEvent.click(await screen.findByRole("button", { name: /#12 Fix the login loop/ }));

    await waitFor(() => expect((screen.getByLabelText("What should the agent do?") as HTMLTextAreaElement).value).toBe("PROMPT"));
    expect(asked).toEqual(["list github 2 ", "list github 2 login", "get github 2 12"]);
    expect(screen.queryByRole("radiogroup", { name: "Issues from" })).toBeNull();
    expect(screen.getByRole("link", { name: "#12" }).getAttribute("href")).toBe("https://github.com/a/b/issues/12");
    expect((screen.getByLabelText("Workspace name") as HTMLInputElement).value).toBe("12-fix-the-login-loop");

    fireEvent.click(screen.getByRole("button", { name: "Create and start agent" }));
    await waitFor(() => expect(calls).toEqual(["create 2 12-fix-the-login-loop", "start 9 claude PROMPT"]));
  });

  it("shows why issues cannot be listed, and clears an issue", async () => {
    const { api } = fakeApi();
    const issues: IssuesApi = {
      ...noLinear,
      list: async () => Promise.reject(new Error("only GitHub repos are supported for now")),
      get: async () => Promise.reject(new Error("unused")),
    };
    render(
      <NewWorkspace repos={repos} agents={agents} api={api} issues={issues} onCreated={vi.fn()} onCancel={vi.fn()} onAddRepo={vi.fn()} onSetUpAgents={vi.fn()} />,
    );
    fireEvent.click(screen.getByRole("button", { name: "Start from an issue" }));
    expect(await screen.findByRole("alert")).toHaveProperty("textContent", "only GitHub repos are supported for now");
    fireEvent.click(screen.getByRole("button", { name: "Close" }));
    expect(screen.queryByRole("group", { name: "Open issues" })).toBeNull();
  });
});

describe("NewWorkspace Linear issues", () => {
  it("offers Linear when its extension is on and has a key", async () => {
    const { api } = fakeApi();
    const asked: string[] = [];
    const on = { enabled: true, team: "", hasKey: true };
    const issues: IssuesApi = {
      ...noLinear,
      linear: async () => on,
      list: async (source) => {
        asked.push(`list ${source}`);
        return source === "linear" ? [{ ref: "ENG-7", label: "ENG-7", title: "Add dark mode", url: "https://linear.app/a/issue/ENG-7" }] : [];
      },
      get: async (source, _repoId, ref) => {
        asked.push(`get ${source} ${ref}`);
        return { ref, label: ref, title: "Add dark mode", url: "https://linear.app/a/issue/ENG-7", prompt: "LINEAR PROMPT" };
      },
    };
    render(
      <NewWorkspace repos={repos} agents={agents} api={api} issues={issues} onCreated={vi.fn()} onCancel={vi.fn()} onAddRepo={vi.fn()} onSetUpAgents={vi.fn()} />,
    );
    fireEvent.click(screen.getByRole("button", { name: "Start from an issue" }));
    fireEvent.click(await screen.findByRole("radio", { name: "Linear" }));
    fireEvent.click(await screen.findByRole("button", { name: /ENG-7 Add dark mode/ }));
    await waitFor(() => expect((screen.getByLabelText("What should the agent do?") as HTMLTextAreaElement).value).toBe("LINEAR PROMPT"));
    expect(asked).toEqual(["list github", "list linear", "get linear ENG-7"]);
    expect((screen.getByLabelText("Workspace name") as HTMLInputElement).value).toBe("eng-7-add-dark-mode");
  });
});

describe("NewWorkspace from a prompt link", () => {
  function renderDraft(api: WorkspacesApi, draft: Draft, branches?: string[]) {
    const onCreated = vi.fn();
    render(
      <NewWorkspace
        repos={repos}
        agents={agents}
        api={api}
        onCreated={onCreated}
        onCancel={vi.fn()}
        onAddRepo={vi.fn()}
        onSetUpAgents={vi.fn()}
        branches={async () => ({ current: "main", branches: (branches ?? ["main"]).map((name) => ({ name, remote: false })) })}
        pulls={async () => []}
        issues={{ linear: async () => ({ enabled: false, hasKey: false }) } as unknown as IssuesApi}
        draft={draft}
      />,
    );
    return onCreated;
  }

  it("fills in the form and starts nothing until you press a button", async () => {
    const { api, calls } = fakeApi();
    const onCreated = renderDraft(api, { task: "Fix the login loop", repo: "web", agent: "codex", base: "release" }, ["main", "release"]);
    expect(screen.getByRole("note").textContent).toContain("This task came from a link");
    expect((screen.getByLabelText("What should the agent do?") as HTMLInputElement).value).toBe("Fix the login loop");
    expect((screen.getByRole("combobox", { name: "Repository" }) as HTMLInputElement).value).toBe("web");
    expect((screen.getByRole("radio", { name: "codex" }) as HTMLInputElement).checked).toBe(true);
    await waitFor(() => expect((screen.getByLabelText("Base branch") as HTMLInputElement).value).toBe("release"));
    expect(calls).toEqual([]);
    expect(onCreated).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole("button", { name: "Create and start agent" }));
    await waitFor(() => expect(onCreated).toHaveBeenCalledWith(9));
    expect(calls).toEqual(['create 2 fix-the-login-loop from {"base":"release"}', "start 9 codex Fix the login loop"]);
  });

  it("names what the link asked for that you do not have, and uses your usual choice", async () => {
    remember("repo", "app");
    const { api } = fakeApi();
    renderDraft(api, { task: "x", repo: "nope", agent: "ghost", base: "gone" });
    await waitFor(() => expect(screen.getByRole("note").textContent).toContain("repository nope, agent ghost, branch gone"));
    expect((screen.getByRole("combobox", { name: "Repository" }) as HTMLInputElement).value).toBe("app");
    expect((screen.getByRole("radio", { name: "claude" }) as HTMLInputElement).checked).toBe(true);
    expect((screen.getByLabelText("Base branch") as HTMLInputElement).value).toBe("");
  });
});
