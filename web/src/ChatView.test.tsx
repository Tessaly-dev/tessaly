// SPDX-License-Identifier: Apache-2.0
import { afterEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { ChatView } from "./ChatView";
import type { ChatApi, ChatState, Item } from "./chatSession";
import type { SocketLike } from "./terminalSession";
import type { Workspace } from "./workspaces";

afterEach(cleanup);

const ws: Workspace = {
  id: 4,
  repoId: 1,
  slug: "fix",
  branch: "tess/fix",
  base: "",
  path: "",
  state: "running",
  createdAt: "",
  agent: "gemini",
  chat: true,
};

function fakeSocket() {
  const sock: SocketLike & { push(msg: object): void } = {
    binaryType: "",
    readyState: 1,
    onopen: null,
    onmessage: null,
    onclose: null,
    send: vi.fn(),
    close: vi.fn(),
    push(msg) {
      act(() => sock.onmessage?.({ data: JSON.stringify(msg) } as MessageEvent));
    },
  };
  return sock;
}

function fakeApi(): ChatApi {
  return {
    send: vi.fn(async () => undefined),
    answer: vi.fn(async () => undefined),
    cancel: vi.fn(async () => undefined),
    mode: vi.fn(async () => undefined),
    model: vi.fn(async () => undefined),
  };
}

const live: ChatState = {
  running: true,
  ready: true,
  working: false,
  mode: "ask",
  modes: [
    { id: "ask", name: "Ask before changes" },
    { id: "auto", name: "Edit files freely" },
  ],
  model: "small",
  models: [
    { id: "small", name: "Small model" },
    { id: "large", name: "Large model" },
  ],
  commands: [
    { name: "review", description: "Review the branch" },
    { name: "test", description: "Run the tests", hint: "test name" },
  ],
};

const items: Item[] = [
  { id: "1", kind: "user", time: "", text: "Fix the <b>login</b>" },
  { id: "2", kind: "thought", time: "", text: "Looking at login.ts" },
  {
    id: "3",
    kind: "tool",
    time: "",
    tool: {
      kind: "edit",
      title: "Edit login.ts",
      status: "completed",
      diffs: [{ path: "src/login.ts", old: "res.cookie(sid)\n", new: "res.clearCookie(sid)\n" }],
    },
  },
  { id: "4", kind: "tool", time: "", tool: { kind: "read", title: "/etc/passwd", status: "completed", outside: true } },
  { id: "5", kind: "agent", time: "", text: "I fixed the **cookie**. <script>alert(1)</script>" },
  { id: "6", kind: "plan", time: "", plan: [{ text: "Run the tests", status: "in_progress" }] },
  {
    id: "7",
    kind: "ask",
    time: "",
    ask: {
      title: "npm test",
      options: [
        { id: "yes", name: "Allow once", kind: "allow_once" },
        { id: "always", name: "Always allow", kind: "allow_always" },
        { id: "no", name: "Reject", kind: "reject_once" },
      ],
    },
  },
];

function setup(state: ChatState = live, confirm = vi.fn(async () => undefined)) {
  const sock = fakeSocket();
  const api = fakeApi();
  render(<ChatView ws={ws} api={api} confirm={confirm} open={() => sock} />);
  sock.push({ type: "state", state });
  for (const item of items) sock.push({ type: "item", item });
  return { sock, api, confirm };
}

describe("ChatView", () => {
  it("shows every kind of item as text", () => {
    setup();
    const log = screen.getByRole("log", { name: "Conversation" });
    expect(within(log).getByText("Fix the <b>login</b>")).toBeTruthy();
    expect(log.querySelector("b")).toBeNull();
    expect(log.querySelector("script")).toBeNull();
    expect(within(log).getByText("cookie").tagName).toBe("STRONG");
    expect(within(log).getByText("Thinking")).toBeTruthy();
    expect(within(log).getByText("+res.clearCookie(sid)")).toBeTruthy();
    expect(within(log).getByText("-res.cookie(sid)")).toBeTruthy();
    expect(within(log).getByText("Outside the worktree")).toBeTruthy();
    expect(within(log).getByLabelText("Plan").textContent).toContain("Run the tests");
  });

  it("answers a permission request, and checks a passkey before always allowing", async () => {
    const { api, confirm, sock } = setup();
    const ask = screen.getByRole("group", { name: "gemini asks permission" });
    fireEvent.click(within(ask).getByRole("button", { name: "Allow once" }));
    await waitFor(() => expect(api.answer).toHaveBeenCalledWith(4, "7", items[6].ask!.options[0]));
    expect(confirm).not.toHaveBeenCalled();

    fireEvent.click(within(ask).getByRole("button", { name: "Always allow" }));
    await waitFor(() => expect(api.answer).toHaveBeenCalledWith(4, "7", items[6].ask!.options[1]));
    expect(confirm).toHaveBeenCalled();

    sock.push({ type: "item", item: { ...items[6], ask: { ...items[6].ask!, chosen: "yes" } } });
    expect(screen.getByText("You chose: Allow once")).toBeTruthy();
  });

  it("says when the permission mode answered for you", () => {
    const { sock } = setup();
    sock.push({ type: "item", item: { ...items[6], ask: { ...items[6].ask!, chosen: "yes", auto: true } } });
    expect(screen.getByText("Allowed by this workspace's permission mode: Allow once")).toBeTruthy();
  });

  it("does not answer when the passkey check fails", async () => {
    const { api } = setup(live, vi.fn(async () => Promise.reject(new Error("No passkey was chosen."))));
    fireEvent.click(screen.getByRole("button", { name: "Always allow" }));
    expect((await screen.findByRole("alert")).textContent).toBe("No passkey was chosen.");
    expect(api.answer).not.toHaveBeenCalled();
  });

  it("sends messages, streams replies, and stops a turn", async () => {
    const { api, sock } = setup();
    const box = screen.getByLabelText("Message to gemini");
    fireEvent.change(box, { target: { value: "and add a test" } });
    fireEvent.keyDown(box, { key: "Enter" });
    await waitFor(() => expect(api.send).toHaveBeenCalledWith(4, "and add a test"));
    await waitFor(() => expect((box as HTMLTextAreaElement).value).toBe(""));

    sock.push({ type: "state", state: { ...live, working: true } });
    sock.push({ type: "item", item: { id: "8", kind: "agent", time: "", text: "Add" } });
    sock.push({ type: "append", id: "8", text: "ing it" });
    expect(screen.getByText("Adding it")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Stop turn" }));
    await waitFor(() => expect(api.cancel).toHaveBeenCalledWith(4));
  });

  it("switches the model and the mode the agent offers", async () => {
    const { api } = setup();
    fireEvent.change(screen.getByRole("combobox", { name: "Model" }), { target: { value: "large" } });
    await waitFor(() => expect(api.model).toHaveBeenCalledWith(4, "large"));
    fireEvent.change(screen.getByRole("combobox", { name: "Mode" }), { target: { value: "auto" } });
    await waitFor(() => expect(api.mode).toHaveBeenCalledWith(4, "auto"));
  });

  it("offers the agent's commands as you type a slash", async () => {
    const { api } = setup();
    const box = screen.getByLabelText("Message to gemini");
    fireEvent.change(box, { target: { value: "/" } });
    const list = screen.getByRole("listbox", { name: "Commands" });
    expect(within(list).getAllByRole("option").map((o) => o.textContent)).toEqual([
      "/reviewReview the branch",
      "/test test nameRun the tests",
    ]);
    expect(box.getAttribute("aria-expanded")).toBe("true");

    // Arrows move, Enter picks, and nothing is sent yet.
    fireEvent.keyDown(box, { key: "ArrowDown" });
    expect(within(list).getAllByRole("option")[1].getAttribute("aria-selected")).toBe("true");
    fireEvent.keyDown(box, { key: "Enter" });
    expect((box as HTMLTextAreaElement).value).toBe("/test ");
    expect(screen.queryByRole("listbox")).toBeNull();
    expect(api.send).not.toHaveBeenCalled();

    // Typing narrows the list, a click picks, and Escape closes it.
    fireEvent.change(box, { target: { value: "/rev" } });
    fireEvent.mouseDown(screen.getByRole("option", { name: /review/ }));
    expect((box as HTMLTextAreaElement).value).toBe("/review ");
    fireEvent.change(box, { target: { value: "/t" } });
    fireEvent.keyDown(box, { key: "Escape" });
    expect(screen.queryByRole("listbox")).toBeNull();
    fireEvent.keyDown(box, { key: "Enter" });
    await waitFor(() => expect(api.send).toHaveBeenCalledWith(4, "/t"));
  });

  it("shows a saved chat with no message box once the agent stops", () => {
    const sock = fakeSocket();
    render(<ChatView ws={{ ...ws, state: "exited" }} api={fakeApi()} open={() => sock} />);
    sock.push({ type: "state", state: { running: false, ready: false, working: false } });
    for (const item of items) sock.push({ type: "item", item });
    expect(screen.queryByLabelText("Message to gemini")).toBeNull();
    expect(screen.getByText("The agent stopped before you answered.")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Allow once" })).toBeNull();
  });
});
