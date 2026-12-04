// SPDX-License-Identifier: Apache-2.0
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { AgentSettings } from "./AgentSettings";
import type { AgentInput, AgentsApi, Preset } from "./agentsApi";
import type { PasskeyApi, PasskeyList } from "./passkey";
import type { Agent } from "./workspaces";

afterEach(cleanup);

const claudePreset: Preset = {
  name: "claude",
  label: "Claude Code",
  command: ["claude", "{prompt}"],
  resume: ["claude", "--continue"],
  path: "/usr/local/bin/claude",
};

function fakeAgents(start: Agent[], presets: Preset[] = []) {
  let list = [...start];
  const api: AgentsApi = {
    list: vi.fn(async () => list),
    presets: vi.fn(async () => presets),
    add: vi.fn(async (a: AgentInput) => {
      const agent: Agent = { ...a, source: "ui" as const };
      list = [...list, agent];
      return agent;
    }),
    update: vi.fn(async (a: AgentInput) => {
      list = list.map((x) => (x.name === a.name ? { ...a, source: "ui" as const } : x));
      return { ...a, source: "ui" as const };
    }),
    remove: vi.fn(async (name: string) => {
      list = list.filter((x) => x.name !== name);
    }),
  };
  return api;
}

function fakePasskeys(state: PasskeyList | null): PasskeyApi {
  return {
    loginOptions: vi.fn(),
    signIn: vi.fn(),
    list: vi.fn(async () => {
      if (state === null) throw new Error("passkeys are off");
      return state;
    }),
    add: vi.fn(),
    verify: vi.fn(async () => undefined),
    remove: vi.fn(),
    resetNotice: vi.fn(),
    dismissResetNotice: vi.fn(),
  } as unknown as PasskeyApi;
}

const noPasskeys: PasskeyList = { passkeys: [], fresh: false, origin: "http://localhost:7777" };
const stalePasskey: PasskeyList = {
  passkeys: [{ id: 1, name: "Laptop", createdAt: "2026-11-28T00:00:00Z", lastUsedAt: null }],
  fresh: false,
  origin: "http://localhost:7777",
};

describe("AgentSettings", () => {
  it("adds an installed CLI in one click", async () => {
    const api = fakeAgents([], [claudePreset, { ...claudePreset, name: "codex", label: "Codex CLI", path: "" }]);
    const onChange = vi.fn();
    render(<AgentSettings api={api} passkeys={fakePasskeys(noPasskeys)} onChange={onChange} />);
    // Only installed CLIs show.
    expect(await screen.findByRole("button", { name: "Add Claude Code" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Add Codex CLI" })).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "Add Claude Code" }));
    await waitFor(() =>
      expect(api.add).toHaveBeenCalledWith({
        name: "claude",
        command: ["claude", "{prompt}"],
        resume: ["claude", "--continue"],
        chat: false,
      }),
    );
    const list = await screen.findByRole("list", { name: "Agents" });
    await waitFor(() => expect(within(list).getByText("claude")).toBeTruthy());
    expect(screen.queryByRole("button", { name: "Add Claude Code" })).toBeNull();
    expect(onChange).toHaveBeenCalled();
  });

  it("adds an agent from the form, one argument per line", async () => {
    const api = fakeAgents([]);
    render(<AgentSettings api={api} passkeys={fakePasskeys(noPasskeys)} onChange={() => undefined} />);
    await screen.findByText("No agents yet.");
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: " aider " } });
    fireEvent.change(screen.getByLabelText("Command, one argument per line"), {
      target: { value: "aider\n--message-file\n{prompt_file}\n" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Add agent" }));
    await waitFor(() =>
      expect(api.add).toHaveBeenCalledWith({
        name: "aider",
        command: ["aider", "--message-file", "{prompt_file}"],
        resume: [],
        chat: false,
      }),
    );
  });

  it("asks for a passkey first when one exists and the last check is old", async () => {
    const api = fakeAgents([]);
    const passkeys = fakePasskeys(stalePasskey);
    render(<AgentSettings api={api} passkeys={passkeys} onChange={() => undefined} />);
    await screen.findByText("No agents yet.");
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "shell" } });
    fireEvent.change(screen.getByLabelText("Command, one argument per line"), { target: { value: "bash" } });
    fireEvent.click(screen.getByRole("button", { name: "Add agent" }));
    await waitFor(() => expect(api.add).toHaveBeenCalled());
    expect(passkeys.verify).toHaveBeenCalled();
  });

  it("does not save when the passkey check fails", async () => {
    const api = fakeAgents([]);
    const passkeys = fakePasskeys(stalePasskey);
    passkeys.verify = vi.fn(async () => Promise.reject(new Error("No passkey was chosen.")));
    render(<AgentSettings api={api} passkeys={passkeys} onChange={() => undefined} />);
    await screen.findByText("No agents yet.");
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "shell" } });
    fireEvent.change(screen.getByLabelText("Command, one argument per line"), { target: { value: "bash" } });
    fireEvent.click(screen.getByRole("button", { name: "Add agent" }));
    expect((await screen.findByRole("alert")).textContent).toBe("No passkey was chosen.");
    expect(api.add).not.toHaveBeenCalled();
  });

  it("edits and removes UI agents, and leaves config.toml agents alone", async () => {
    const api = fakeAgents([
      { name: "claude", command: ["claude", "{prompt}"], source: "ui" },
      { name: "shell", command: ["bash"], source: "config" },
    ]);
    render(<AgentSettings api={api} passkeys={fakePasskeys(null)} onChange={() => undefined} />);
    expect(await screen.findByText("Set in config.toml")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Edit shell" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Remove shell" })).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "Edit claude" }));
    const name = screen.getByLabelText("Name") as HTMLInputElement;
    expect(name.value).toBe("claude");
    expect(name.disabled).toBe(true);
    fireEvent.change(screen.getByLabelText("Resume command, optional"), { target: { value: "claude\n--continue" } });
    fireEvent.click(screen.getByRole("button", { name: "Save changes" }));
    await waitFor(() =>
      expect(api.update).toHaveBeenCalledWith({
        name: "claude",
        command: ["claude", "{prompt}"],
        resume: ["claude", "--continue"],
        chat: false,
      }),
    );

    fireEvent.click(await screen.findByRole("button", { name: "Remove claude" }));
    await waitFor(() => expect(api.remove).toHaveBeenCalledWith("claude"));
  });

  it("adds chat presets as chat agents and shows how to install missing ones", async () => {
    const chatPreset: Preset = { name: "gemini", label: "Gemini CLI", command: ["gemini", "--acp"], chat: true, path: "/bin/gemini" };
    const missing: Preset = {
      name: "codex",
      label: "Codex CLI",
      command: ["codex-acp"],
      chat: true,
      install: "npm install -g codex-acp",
      path: "",
    };
    const api = fakeAgents([], [chatPreset, missing]);
    render(<AgentSettings api={api} passkeys={fakePasskeys(noPasskeys)} onChange={() => undefined} />);
    const install = await screen.findByRole("list", { name: "Adapters to install" });
    expect(within(install).getByText("npm install -g codex-acp")).toBeTruthy();
    fireEvent.click(await screen.findByRole("button", { name: "Add Gemini CLI" }));
    await waitFor(() =>
      expect(api.add).toHaveBeenCalledWith({ name: "gemini", command: ["gemini", "--acp"], resume: [], chat: true }),
    );
  });

  it("keeps the chat setting when editing, and hides resume for chat agents", async () => {
    const api = fakeAgents([{ name: "oc", command: ["opencode", "acp"], chat: true, source: "ui" }]);
    render(<AgentSettings api={api} passkeys={fakePasskeys(noPasskeys)} onChange={() => undefined} />);
    expect(await screen.findByText("Chat")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Edit oc" }));
    expect((screen.getByLabelText("Speaks ACP, so show it as a chat") as HTMLInputElement).checked).toBe(true);
    expect(screen.queryByLabelText("Resume command, optional")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Save changes" }));
    await waitFor(() =>
      expect(api.update).toHaveBeenCalledWith({ name: "oc", command: ["opencode", "acp"], resume: [], chat: true }),
    );
  });

  it("shows the daemon's error", async () => {
    const api = fakeAgents([]);
    api.add = vi.fn(async () => Promise.reject(new Error('cannot find the program "clade" on the PATH of tess serve')));
    render(<AgentSettings api={api} passkeys={fakePasskeys(noPasskeys)} onChange={() => undefined} />);
    await screen.findByText("No agents yet.");
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "claude" } });
    fireEvent.change(screen.getByLabelText("Command, one argument per line"), { target: { value: "clade" } });
    fireEvent.click(screen.getByRole("button", { name: "Add agent" }));
    expect((await screen.findByRole("alert")).textContent).toContain("cannot find the program");
  });
});
