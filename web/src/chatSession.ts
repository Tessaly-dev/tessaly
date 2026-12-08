// SPDX-License-Identifier: Apache-2.0
import { apiFetch, errorFrom } from "./http";
import { terminalProtocols, type SocketLike } from "./terminalSession";

// The chat of a workspace whose agent speaks ACP. Every string here comes
// from the agent and is untrusted: the UI renders it as text, or through
// the Markdown subset in markdown.tsx, never as HTML.

export type Diff = { path: string; old: string; new: string; newFile?: boolean };
export type Tool = {
  kind: string;
  title: string;
  status: string;
  paths?: string[];
  outside?: boolean;
  diffs?: Diff[];
  output?: string;
};
export type Option = { id: string; name: string; kind: string };
// auto is true when Tessaly answered for you, because the workspace's
// permission mode allows the action.
export type Ask = { title: string; detail?: string; options: Option[]; chosen?: string; auto?: boolean };
export type PlanEntry = { text: string; status: string };
export type Item = {
  id: string;
  kind: "user" | "agent" | "thought" | "tool" | "plan" | "ask" | "notice";
  time: string;
  text?: string;
  cut?: boolean;
  tool?: Tool;
  plan?: PlanEntry[];
  ask?: Ask;
};
export type Choice = { id: string; name: string; description?: string };
export type ChatState = {
  running: boolean;
  ready: boolean;
  working: boolean;
  mode?: string;
  modes?: Choice[];
  model?: string;
  models?: Choice[];
  commands?: Command[];
};

// Command is a slash command or skill the agent offers, such as /review.
export type Command = { name: string; description?: string; hint?: string };

const maxShownCommands = 8;

// matchCommands returns the commands to offer while you type message: only
// while it is a slash and part of one word, names that start with what you
// typed first, then names that contain it.
export function matchCommands(commands: Command[] | undefined, message: string): Command[] {
  const m = /^\/(\S*)$/.exec(message);
  if (!m || !commands) return [];
  const q = m[1].toLowerCase();
  const starts = commands.filter((c) => c.name.toLowerCase().startsWith(q));
  const has = commands.filter((c) => !c.name.toLowerCase().startsWith(q) && c.name.toLowerCase().includes(q));
  return [...starts, ...has].slice(0, maxShownCommands);
}

export type Chat = { state: ChatState; items: Item[] };

export const emptyChat: Chat = { state: { running: false, ready: false, working: false }, items: [] };

type Update =
  | { type: "state"; state: ChatState }
  | { type: "item"; item: Item }
  | { type: "append"; id: string; text: string };

// apply returns chat with one update from the socket applied. A message
// that does not parse, or of an unknown type, leaves chat as it is.
export function apply(chat: Chat, raw: string): Chat {
  let u: Update;
  try {
    u = JSON.parse(raw) as Update;
  } catch {
    return chat;
  }
  switch (u?.type) {
    case "state":
      return u.state ? { ...chat, state: u.state } : chat;
    case "item": {
      if (!u.item || typeof u.item.id !== "string") return chat;
      const i = chat.items.findIndex((it) => it.id === u.item.id);
      if (i < 0) return { ...chat, items: [...chat.items, u.item] };
      const items = chat.items.slice();
      items[i] = u.item;
      return { ...chat, items };
    }
    case "append": {
      const i = chat.items.findIndex((it) => it.id === u.id);
      if (i < 0 || typeof u.text !== "string") return chat;
      const items = chat.items.slice();
      items[i] = { ...items[i], text: (items[i].text ?? "") + u.text };
      return { ...chat, items };
    }
    default:
      return chat;
  }
}

// chatUrl returns the chat socket URL for a workspace on this origin.
export function chatUrl(id: number, loc: Location = window.location): string {
  const scheme = loc.protocol === "https:" ? "wss:" : "ws:";
  return `${scheme}//${loc.host}/api/v1/workspaces/${encodeURIComponent(String(id))}/chat`;
}

// connectChat feeds each text message from the socket to onUpdate. It
// returns a function that ends the session. The socket starts with a
// snapshot, so a reconnect needs no other state.
export function connectChat(socket: SocketLike, onMessage: (raw: string) => void, onClose?: () => void): () => void {
  socket.onmessage = (ev) => {
    if (typeof ev.data === "string") onMessage(ev.data);
  };
  socket.onclose = () => onClose?.();
  return () => {
    socket.onclose = null;
    socket.close();
  };
}

export function openChatSocket(id: number): WebSocket {
  return new WebSocket(chatUrl(id), terminalProtocols());
}

export type ChatApi = {
  send(id: number, text: string): Promise<void>;
  answer(id: number, ask: string, option: Option): Promise<void>;
  cancel(id: number): Promise<void>;
  mode(id: number, mode: string): Promise<void>;
  model(id: number, model: string): Promise<void>;
};

export function chatApi(fetcher: typeof fetch = apiFetch): ChatApi {
  async function post(id: number, action: string, what: string, body?: unknown) {
    const res = await fetcher(`/api/v1/workspaces/${encodeURIComponent(String(id))}/chat/${action}`, {
      method: "POST",
      headers: body === undefined ? {} : { "Content-Type": "application/json" },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
    if (!res.ok) throw await errorFrom(res, what);
  }
  return {
    send: (id, text) => post(id, "messages", "sending your message", { text }),
    // "Always allow" has its own route, which can ask for a fresh passkey.
    answer: (id, ask, option) =>
      post(id, option.kind === "allow_always" ? "answer-always" : "answer", "answering the agent", {
        ask,
        option: option.id,
      }),
    cancel: (id) => post(id, "cancel", "stopping the turn"),
    mode: (id, mode) => post(id, "mode", "changing the mode", { id: mode }),
    model: (id, model) => post(id, "model", "changing the model", { id: model }),
  };
}

// lineDiff compares two texts line by line. Long texts skip the comparison
// and show every old line as removed and every new one as added.
export type DiffLine = { sign: " " | "+" | "-"; text: string };

export function lineDiff(oldText: string, newText: string): DiffLine[] {
  const a = oldText === "" ? [] : oldText.replace(/\n$/, "").split("\n");
  const b = newText === "" ? [] : newText.replace(/\n$/, "").split("\n");
  if (a.length * b.length > 250_000) {
    return [...a.map((text) => ({ sign: "-" as const, text })), ...b.map((text) => ({ sign: "+" as const, text }))];
  }
  // Longest common subsequence, then walk it.
  const n = a.length;
  const m = b.length;
  const lcs: number[][] = Array.from({ length: n + 1 }, () => new Array<number>(m + 1).fill(0));
  for (let i = n - 1; i >= 0; i--)
    for (let j = m - 1; j >= 0; j--) lcs[i][j] = a[i] === b[j] ? lcs[i + 1][j + 1] + 1 : Math.max(lcs[i + 1][j], lcs[i][j + 1]);
  const out: DiffLine[] = [];
  let i = 0;
  let j = 0;
  while (i < n && j < m) {
    if (a[i] === b[j]) {
      out.push({ sign: " ", text: a[i] });
      i++;
      j++;
    } else if (lcs[i + 1][j] >= lcs[i][j + 1]) out.push({ sign: "-", text: a[i++] });
    else out.push({ sign: "+", text: b[j++] });
  }
  while (i < n) out.push({ sign: "-", text: a[i++] });
  while (j < m) out.push({ sign: "+", text: b[j++] });
  return out;
}
