// SPDX-License-Identifier: Apache-2.0
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { App } from "./App";
import type { AuthApi } from "./api";
import type { ReposApi } from "./reposApi";
import type { WorkspacesApi } from "./workspaces";
import type { LoginOptions, PasskeyApi } from "./passkey";
import type { UpdatesApi } from "./updatesApi";

// xterm.js needs a real browser. Its socket logic is tested in terminalSession.test.ts.
vi.mock("./Terminal", () => ({ Terminal: () => null }));

afterEach(cleanup);

const noRepos: ReposApi = {
  list: async () => [],
  add: async () => Promise.reject(new Error("unused")),
  remove: async () => undefined,
};

const noWorkspaces: WorkspacesApi = {
  list: async () => [],
  create: async () => Promise.reject(new Error("unused")),
  archive: async () => Promise.reject(new Error("unused")),
  agents: async () => [],
  start: async () => Promise.reject(new Error("unused")),
  stop: async () => Promise.reject(new Error("unused")),
  resume: async () => Promise.reject(new Error("unused")),
};

const healthy = async () => ({ status: "ok", version: "v0.0.1" });

function fakeAuth(signedIn: boolean, token = "good"): AuthApi & { calls: string[] } {
  let state = signedIn;
  const calls: string[] = [];
  return {
    calls,
    isSignedIn: async () => state,
    signIn: async (t: string) => {
      calls.push(`signIn:${t}`);
      if (t !== token) throw new Error("That token is not right.");
      state = true;
    },
    signOut: async () => {
      calls.push("signOut");
      state = false;
    },
  };
}

describe("App", () => {
  it("shows the daemon version when healthy", async () => {
    render(<App repos={noRepos} workspaces={noWorkspaces} load={healthy} auth={fakeAuth(true)} />);
    expect(await screen.findByText("Daemon ok, version v0.0.1")).toBeTruthy();
  });

  it("shows an error when the daemon is unreachable", async () => {
    render(<App repos={noRepos} workspaces={noWorkspaces} load={async () => Promise.reject(new Error("boom"))} auth={fakeAuth(true)} />);
    expect(await screen.findByText("Daemon unreachable: boom")).toBeTruthy();
  });

  it("asks for the token when signed out, and signs in", async () => {
    const auth = fakeAuth(false);
    render(<App repos={noRepos} workspaces={noWorkspaces} load={healthy} auth={auth} />);

    const input = await screen.findByLabelText("Token");
    fireEvent.change(input, { target: { value: "bad" } });
    fireEvent.click(screen.getByRole("button", { name: "Sign in" }));
    expect(await screen.findByRole("alert")).toHaveProperty("textContent", "That token is not right.");

    fireEvent.change(input, { target: { value: " good " } });
    fireEvent.click(screen.getByRole("button", { name: "Sign in" }));
    expect(await screen.findByRole("button", { name: "Sign out" })).toBeTruthy();
    expect(auth.calls).toEqual(["signIn:bad", "signIn:good"]);
  });

  it("signs in with the token from the link", async () => {
    const auth = fakeAuth(false);
    render(<App repos={noRepos} workspaces={noWorkspaces} load={healthy} auth={auth} initialToken="good" />);
    expect(await screen.findByRole("button", { name: "Sign out" })).toBeTruthy();
    expect(auth.calls).toContain("signIn:good");
  });

  it("shows the sign-in form when the link token is wrong", async () => {
    render(<App repos={noRepos} workspaces={noWorkspaces} load={healthy} auth={fakeAuth(false)} initialToken="stale" />);
    expect(await screen.findByLabelText("Token")).toBeTruthy();
  });

  it("shows a new version above the page, and the switch in Settings", async () => {
    const updates: UpdatesApi = {
      status: async () => ({
        enabled: true, locked: false, channel: "stable", current: "v0.1.0", latest: "v0.2.0", available: true,
        changelogUrl: "https://tessaly.dev/changelog/#v0.2.0",
      }),
      setEnabled: async () => Promise.reject(new Error("unused")),
    };
    render(<App repos={noRepos} workspaces={noWorkspaces} load={healthy} auth={fakeAuth(true)} updates={updates} />);
    expect(await screen.findByText(/Tessaly v0\.2\.0 is available/)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Settings" }));
    fireEvent.click(screen.getByRole("button", { name: "Updates" }));
    expect((screen.getByRole("checkbox", { name: "Tell me when a new version is out" }) as HTMLInputElement).checked).toBe(true);
  });

  it("signs out", async () => {
    render(<App repos={noRepos} workspaces={noWorkspaces} load={healthy} auth={fakeAuth(true)} />);
    fireEvent.click(await screen.findByRole("button", { name: "Sign out" }));
    expect(await screen.findByLabelText("Token")).toBeTruthy();
  });
});

function fakePasskeys(options: LoginOptions): PasskeyApi & { calls: string[] } {
  const calls: string[] = [];
  return {
    calls,
    loginOptions: async () => options,
    signIn: async () => {
      calls.push("signIn");
    },
    list: async () => ({ passkeys: [], fresh: false, origin: options.passkeyOrigin }),
    add: async () => undefined,
    verify: async () => undefined,
    remove: async () => undefined,
    resetNotice: async () => null,
    dismissResetNotice: async () => undefined,
  };
}

describe("App passkey sign-in", () => {
  afterEach(() => vi.unstubAllGlobals());

  it("signs in with a passkey when token sign-in is off", async () => {
    vi.stubGlobal("PublicKeyCredential", function PublicKeyCredential() {});
    const passkeys = fakePasskeys({ token: false, passkey: true, passkeyOrigin: window.location.origin });
    render(<App repos={noRepos} workspaces={noWorkspaces} load={healthy} auth={fakeAuth(false)} passkeys={passkeys} />);
    fireEvent.click(await screen.findByRole("button", { name: "Sign in with a passkey" }));
    expect(await screen.findByRole("button", { name: "Sign out" })).toBeTruthy();
    expect(passkeys.calls).toEqual(["signIn"]);
    expect(screen.queryByLabelText("Token")).toBeNull();
  });

  it("links to the passkey address from another address", async () => {
    vi.stubGlobal("PublicKeyCredential", function PublicKeyCredential() {});
    const passkeys = fakePasskeys({ token: false, passkey: true, passkeyOrigin: "http://localhost:7777" });
    render(<App repos={noRepos} workspaces={noWorkspaces} load={healthy} auth={fakeAuth(false)} passkeys={passkeys} />);
    expect(await screen.findByRole("link", { name: "http://localhost:7777" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Sign in with a passkey" })).toBeNull();
    expect(screen.getByText(/tess auth reset/)).toBeTruthy();
  });

  it("offers both while token sign-in stays on", async () => {
    vi.stubGlobal("PublicKeyCredential", function PublicKeyCredential() {});
    const passkeys = fakePasskeys({ token: true, passkey: true, passkeyOrigin: window.location.origin });
    render(<App repos={noRepos} workspaces={noWorkspaces} load={healthy} auth={fakeAuth(false)} passkeys={passkeys} />);
    expect(await screen.findByRole("button", { name: "Sign in with a passkey" })).toBeTruthy();
    expect(screen.getByLabelText("Token")).toBeTruthy();
  });
});

describe("App menu", () => {
  afterEach(() => localStorage.clear());

  const oneWorkspace: WorkspacesApi = {
    ...noWorkspaces,
    list: async () => [
      { id: 1, repoId: 1, slug: "fix-login", branch: "tess/fix-login", base: "main", path: "/wt", state: "running", waiting: true, agent: "aider", createdAt: "" },
    ],
    agents: async () => [{ name: "aider", command: ["aider"] }],
  };
  const menu = () => screen.getByRole("navigation", { name: "Main menu" });
  const current = () => menu().querySelector('[aria-current="page"]')?.textContent;

  it("moves between pages from the menu", async () => {
    render(<App repos={noRepos} workspaces={oneWorkspace} load={healthy} auth={fakeAuth(true)} />);
    expect(await screen.findByRole("heading", { level: 1, name: "Needs you" })).toBeTruthy();
    expect(current()).toBe("Home1");
    expect(screen.getByRole("status").textContent).toBe("Daemon ok, version v0.0.1");

    // The list and board are two views of Home, and the choice is kept.
    fireEvent.click(screen.getByRole("button", { name: "Board" }));
    expect(screen.getByRole("heading", { level: 1, name: "All work" })).toBeTruthy();
    expect(localStorage.getItem("tessaly.last.view")).toBe("board");
    fireEvent.click(screen.getByRole("button", { name: "List" }));

    // A row's action opens the workspace, which stays under Home in the menu.
    fireEvent.click(screen.getByRole("button", { name: "Reply: fix-login" }));
    expect(screen.getByRole("heading", { level: 1, name: "Fix login" })).toBeTruthy();
    expect(current()).toBe("Home1");
    fireEvent.click(within(menu()).getByRole("button", { name: /^Home/ }));

    fireEvent.click(screen.getByRole("button", { name: "Repositories" }));
    expect(screen.getByRole("heading", { level: 1, name: "Repositories" })).toBeTruthy();
    expect(current()).toBe("Repositories");

    fireEvent.click(screen.getByRole("button", { name: "Settings" }));
    expect(screen.getByRole("heading", { level: 2, name: "Agents" })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Sign-in and passkeys" }));
    expect(await screen.findByRole("heading", { level: 2, name: "Passkeys" })).toBeTruthy();
  });

  it("opens a prompt link as a draft in New workspace, and clears it from the address", async () => {
    const appRepo: ReposApi = { ...noRepos, list: async () => [{ id: 1, name: "app", path: "/src/app", addedAt: "" }] };
    window.history.replaceState(null, "", "/?task=Fix+the+login+loop&repo=app");
    render(<App repos={appRepo} workspaces={oneWorkspace} load={healthy} auth={fakeAuth(true)} />);
    expect(await screen.findByRole("heading", { level: 1, name: "New workspace" })).toBeTruthy();
    expect(screen.getByRole("note").textContent).toContain("This task came from a link");
    expect(((await screen.findByLabelText("What should the agent do?")) as HTMLTextAreaElement).value).toBe("Fix the login loop");
    expect(window.location.search).toBe("");

    // Leaving the page drops the draft.
    fireEvent.click(within(menu()).getByRole("button", { name: /^Home/ }));
    fireEvent.click(screen.getByRole("button", { name: /New workspace/ }));
    expect((screen.getByLabelText("What should the agent do?") as HTMLTextAreaElement).value).toBe("");
    expect(screen.queryByRole("note")).toBeNull();
  });

  it("opens New workspace from the button or the N key, but not while typing", async () => {
    render(<App repos={noRepos} workspaces={oneWorkspace} load={healthy} auth={fakeAuth(true)} />);
    await screen.findByRole("heading", { level: 1, name: "Needs you" });

    fireEvent.click(screen.getByRole("button", { name: /New workspace/ }));
    expect(screen.getByRole("heading", { level: 1, name: "New workspace" })).toBeTruthy();
    fireEvent.click(within(menu()).getByRole("button", { name: /^Home/ }));

    const input = document.createElement("input");
    document.body.append(input);
    fireEvent.keyDown(input, { key: "n" });
    expect(screen.queryByRole("heading", { level: 1, name: "New workspace" })).toBeNull();
    input.remove();

    fireEvent.keyDown(window, { key: "n" });
    expect(screen.getByRole("heading", { level: 1, name: "New workspace" })).toBeTruthy();
  });

  it("opens the command bar with Ctrl+K and runs a command", async () => {
    render(<App repos={noRepos} workspaces={oneWorkspace} load={healthy} auth={fakeAuth(true)} />);
    await screen.findByRole("heading", { level: 1, name: "Needs you" });

    fireEvent.keyDown(window, { key: "k", ctrlKey: true });
    const bar = screen.getByRole("dialog", { name: "Command bar" });
    const search = within(bar).getByRole("combobox");
    fireEvent.change(search, { target: { value: "fix" } });
    expect(within(bar).getAllByRole("option").map((o) => o.textContent)).toEqual(["Fix loginrepo 1 · Waiting for you"]);
    fireEvent.keyDown(search, { key: "Enter" });
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(screen.getByRole("heading", { level: 1, name: "Fix login" })).toBeTruthy();

    // Cmd+K works too, and Escape closes the bar.
    fireEvent.keyDown(window, { key: "k", metaKey: true });
    fireEvent.keyDown(within(screen.getByRole("dialog", { name: "Command bar" })).getByRole("combobox"), { key: "Escape" });
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("leaves Ctrl+K to the terminal", async () => {
    render(<App repos={noRepos} workspaces={oneWorkspace} load={healthy} auth={fakeAuth(true)} />);
    await screen.findByRole("heading", { level: 1, name: "Needs you" });
    const term = document.createElement("div");
    term.className = "terminal";
    document.body.append(term);
    fireEvent.keyDown(term, { key: "k", ctrlKey: true });
    expect(screen.queryByRole("dialog")).toBeNull();
    term.remove();
  });

  it("goes to a page with G and a letter, and lists shortcuts with ?", async () => {
    render(<App repos={noRepos} workspaces={oneWorkspace} load={healthy} auth={fakeAuth(true)} />);
    await screen.findByRole("heading", { level: 1, name: "Needs you" });

    fireEvent.keyDown(window, { key: "g" });
    fireEvent.keyDown(window, { key: "r" });
    expect(current()).toBe("Repositories");
    fireEvent.keyDown(window, { key: "g" });
    fireEvent.keyDown(window, { key: "b" });
    expect(screen.getByRole("heading", { level: 1, name: "All work" })).toBeTruthy();
    // R alone does nothing.
    fireEvent.keyDown(window, { key: "r" });
    expect(current()).toBe("Home1");

    fireEvent.keyDown(window, { key: "?" });
    const keys = screen.getByRole("dialog", { name: "Keyboard shortcuts" });
    // Letters do nothing while the dialog is open.
    fireEvent.keyDown(window, { key: "c" });
    expect(screen.queryByRole("heading", { level: 1, name: "New workspace" })).toBeNull();
    fireEvent.click(within(keys).getByRole("button", { name: "Close" }));
    fireEvent.keyDown(window, { key: "c" });
    expect(screen.getByRole("heading", { level: 1, name: "New workspace" })).toBeTruthy();
  });
});
