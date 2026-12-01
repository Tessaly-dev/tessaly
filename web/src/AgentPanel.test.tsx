// SPDX-License-Identifier: Apache-2.0
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { AgentPanel } from "./AgentPanel";
import type { Workspace, WorkspacesApi } from "./workspaces";

afterEach(() => {
  cleanup();
  localStorage.clear();
});

const ws: Workspace = { id: 1, repoId: 1, slug: "fix", branch: "tess/fix", base: "", path: "", state: "ready", createdAt: "" };

function fakeApi(over: Partial<WorkspacesApi> = {}): WorkspacesApi {
  return {
    list: async () => [],
    create: async () => ws,
    archive: async () => ws,
    agents: async () => [],
    start: vi.fn(async () => ({ ...ws, state: "running" })),
    stop: vi.fn(async () => ({ ...ws, state: "exited" })),
    resume: vi.fn(async () => ({ ...ws, state: "running" })),
    ...over,
  };
}

const agents = [
  { name: "aider", command: ["aider"] },
  { name: "codex", command: ["codex"] },
];

describe("AgentPanel", () => {
  it("starts the chosen agent with the task, and remembers the agent", async () => {
    const api = fakeApi();
    const onChange = vi.fn(async () => undefined);
    render(<AgentPanel ws={ws} agents={agents} api={api} onChange={onChange} />);

    fireEvent.change(screen.getByRole("combobox", { name: "Agent" }), { target: { value: "codex" } });
    fireEvent.change(screen.getByLabelText("What should the agent do?"), { target: { value: "fix the login" } });
    fireEvent.click(screen.getByRole("button", { name: "Start agent" }));

    await vi.waitFor(() => expect(onChange).toHaveBeenCalled());
    expect(api.start).toHaveBeenCalledWith(1, "codex", "fix the login");
    cleanup();

    // The next start offers the agent used last.
    render(<AgentPanel ws={{ ...ws, agent: "codex", state: "exited", exitCode: 0 }} agents={agents} api={api} onChange={onChange} terminal={() => null} />);
    expect((screen.getByRole("combobox", { name: "Agent" }) as HTMLSelectElement).value).toBe("codex");
    expect(screen.getByLabelText("What should the agent do next?")).toBeTruthy();
  });

  it("shows a terminal agent as text first, and the live terminal on request", () => {
    const seen: string[] = [];
    const terminal = (p: { workspaceId: number; session: string }) => {
      seen.push(`terminal ${p.workspaceId}:${p.session}`);
      return <div>terminal</div>;
    };
    const screenView = (p: { workspaceId: number; session: string }) => {
      seen.push(`screen ${p.workspaceId}:${p.session}`);
      return <div>screen text</div>;
    };
    const props = { agents, api: fakeApi(), onChange: async () => undefined, terminal, screen: screenView };
    const { rerender } = render(<AgentPanel ws={ws} {...props} />);
    expect(screen.queryByText("screen text")).toBeNull();

    rerender(<AgentPanel ws={{ ...ws, state: "running", agent: "aider" }} {...props} />);
    expect(screen.getByText("screen text")).toBeTruthy();
    expect(screen.getByText(/aider has no chat connection/)).toBeTruthy();
    expect(seen.at(-1)).toBe("screen 1:running-aider");

    fireEvent.click(screen.getByRole("button", { name: "Terminal" }));
    expect(screen.getByText("terminal")).toBeTruthy();
    expect(seen.at(-1)).toBe("terminal 1:running-aider");
    expect(screen.getByRole("button", { name: "Terminal" }).getAttribute("aria-pressed")).toBe("true");
    cleanup();

    // The choice is remembered.
    render(<AgentPanel ws={{ ...ws, state: "running", agent: "aider" }} {...props} />);
    expect(screen.getByText("terminal")).toBeTruthy();
  });

  it("sends messages to a running terminal agent", () => {
    const sent: string[] = [];
    const screenView = (p: { input: { current: ((text: string) => void) | null } }) => {
      p.input.current = (text) => sent.push(text);
      return null;
    };
    const running = { ...ws, state: "running", agent: "aider", waiting: true };
    render(<AgentPanel ws={running} agents={agents} api={fakeApi()} onChange={async () => undefined} screen={screenView} />);

    expect(screen.getByRole("status").textContent).toContain("aider is probably waiting for your reply");
    const box = screen.getByLabelText("Message to aider");
    fireEvent.change(box, { target: { value: "use the old cookie" } });
    fireEvent.click(screen.getByRole("button", { name: "Send" }));
    expect(sent).toEqual(["use the old cookie"]);
    expect((box as HTMLTextAreaElement).value).toBe("");

    // Enter sends, Shift+Enter does not, and an empty box sends nothing.
    fireEvent.change(box, { target: { value: "line one" } });
    fireEvent.keyDown(box, { key: "Enter", shiftKey: true });
    fireEvent.keyDown(box, { key: "Enter" });
    fireEvent.keyDown(box, { key: "Enter" });
    fireEvent.click(screen.getByRole("button", { name: "y" }));
    expect(sent).toEqual(["use the old cookie", "line one", "y"]);
  });

  it("shows a chat agent as a chat, with no view switch or terminal message box", () => {
    const chat = (p: { ws: Workspace }) => <div>chat with {p.ws.agent}</div>;
    const running = { ...ws, state: "running", agent: "gemini", chat: true, waiting: true };
    const { rerender } = render(
      <AgentPanel ws={running} agents={agents} api={fakeApi()} onChange={async () => undefined} chat={chat} />,
    );
    expect(screen.getByText("chat with gemini")).toBeTruthy();
    expect(screen.queryByRole("group", { name: "View" })).toBeNull();
    expect(screen.queryByLabelText("Message to gemini")).toBeNull();

    // After the run, the chat stays and the start form comes back.
    rerender(
      <AgentPanel ws={{ ...running, state: "exited", exitCode: 0 }} agents={agents} api={fakeApi()} onChange={async () => undefined} chat={chat} />,
    );
    expect(screen.getByText("chat with gemini")).toBeTruthy();
    expect(screen.getByLabelText("What should the agent do next?")).toBeTruthy();
  });

  it("sends you to Settings to add an agent", () => {
    const onSetUp = vi.fn();
    render(<AgentPanel ws={ws} agents={[]} api={fakeApi()} onChange={async () => undefined} onSetUpAgents={onSetUp} />);
    expect(screen.getByText(/No agents set up yet/)).toBeTruthy();
    expect(screen.queryByText(/config.toml/)).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Set up an agent" }));
    expect(onSetUp).toHaveBeenCalled();
  });

  it("shows the daemon's error", async () => {
    const api = fakeApi({ start: async () => Promise.reject(new Error("no such agent")) });
    render(<AgentPanel ws={ws} agents={agents} api={api} onChange={async () => undefined} />);
    fireEvent.click(screen.getByRole("button", { name: "Start agent" }));
    expect((await screen.findByRole("alert")).textContent).toBe("no such agent");
  });
});
