// SPDX-License-Identifier: Apache-2.0
import { useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent } from "react";
import {
  apply,
  connectChat,
  emptyChat,
  lineDiff,
  matchCommands,
  openChatSocket,
  type Chat,
  type ChatApi,
  type Command,
  type Diff,
  type Item,
  type Option,
  type Tool,
} from "./chatSession";
import { Markdown } from "./markdown";
import type { SocketLike } from "./terminalSession";
import type { Workspace } from "./workspaces";

type Props = {
  ws: Workspace;
  api: ChatApi;
  // confirm asks for a fresh passkey check, which "Always allow" needs once
  // you have a passkey.
  confirm?: () => Promise<void>;
  // onChange runs when the stream ends, so the page reloads the workspace.
  onChange?: () => void;
  // open makes the socket. Tests pass a fake.
  open?: (id: number) => SocketLike;
};

const toolLabels: Record<string, string> = {
  read: "Read",
  edit: "Edit",
  delete: "Delete",
  move: "Move",
  search: "Search",
  execute: "Run",
  think: "Think",
  fetch: "Fetch",
};

const statusLabels: Record<string, string> = {
  pending: "Waiting",
  in_progress: "Running",
  completed: "Done",
  failed: "Failed",
};

// ChatView shows a chat agent's conversation: your messages, its replies,
// its tool calls with their diffs and output, its plan, and its permission
// requests, which you answer here.
export function ChatView({ ws, api, confirm, onChange, open = openChatSocket }: Props) {
  const [chat, setChat] = useState<Chat>(emptyChat);
  const [gen, setGen] = useState(0);
  const [message, setMessage] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  // The command picker: which match is highlighted, and whether Escape
  // closed it for what you typed.
  const [active, setActive] = useState(0);
  const [closedFor, setClosedFor] = useState<string | null>(null);
  const running = ws.state === "running";
  const runningRef = useRef(running);
  runningRef.current = running;
  const onChangeRef = useRef(onChange);
  onChangeRef.current = onChange;
  const stream = useRef<HTMLDivElement>(null);
  const atBottom = useRef(true);
  const agent = ws.agent ?? "The agent";

  // Connect again when the agent starts or stops. The socket starts with a
  // full snapshot, so the chat resets first.
  useEffect(() => {
    setChat(emptyChat);
    let timer = 0;
    const end = connectChat(
      open(ws.id),
      (raw) => setChat((c) => apply(c, raw)),
      () => {
        onChangeRef.current?.();
        // The stream ends when the agent exits or this page falls behind.
        if (runningRef.current) timer = window.setTimeout(() => setGen((g) => g + 1), 1000);
      },
    );
    return () => {
      window.clearTimeout(timer);
      end();
    };
  }, [ws.id, ws.state, ws.agent, gen, open]);

  // Keep the newest item in view while you are at the bottom.
  useLayoutEffect(() => {
    const el = stream.current;
    if (el && atBottom.current) el.scrollTop = el.scrollHeight;
  }, [chat.items]);

  async function act(action: () => Promise<void>): Promise<boolean> {
    setBusy(true);
    setError(null);
    try {
      await action();
      return true;
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : String(err));
      return false;
    } finally {
      setBusy(false);
    }
  }

  async function send() {
    const text = message;
    if (!text.trim()) return;
    if (await act(() => api.send(ws.id, text))) setMessage("");
  }

  function answer(item: Item, option: Option) {
    void act(async () => {
      if (option.kind === "allow_always" && confirm) await confirm();
      await api.answer(ws.id, item.id, option);
    });
  }

  function change(text: string) {
    setMessage(text);
    setActive(0);
  }

  function pick(c: Command) {
    change(`/${c.name} `);
  }

  // Enter sends, Shift+Enter starts a new line, as in chat apps. While the
  // command picker is open, arrows move through it, Enter or Tab picks, and
  // Escape closes it.
  function onKey(e: KeyboardEvent<HTMLTextAreaElement>) {
    if (picking && !e.nativeEvent.isComposing) {
      const n = matches.length;
      if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        e.preventDefault();
        setActive((a) => (a + (e.key === "ArrowDown" ? 1 : n - 1)) % n);
        return;
      }
      if ((e.key === "Enter" && !e.shiftKey) || e.key === "Tab") {
        e.preventDefault();
        pick(matches[Math.min(active, n - 1)]);
        return;
      }
      if (e.key === "Escape") {
        e.preventDefault();
        setClosedFor(message);
        return;
      }
    }
    if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
      e.preventDefault();
      void send();
    }
  }

  const { state } = chat;
  const live = running && state.running;
  const asking = chat.items.some((it) => it.kind === "ask" && !it.ask?.chosen);
  const matches = matchCommands(state.commands, message);
  const picking = matches.length > 0 && closedFor !== message;
  const activeId = picking ? `chat-command-${ws.id}-${Math.min(active, matches.length - 1)}` : undefined;

  return (
    <section className="chat" aria-label={`Chat with ${agent}`}>
      <div
        className="chat-stream"
        ref={stream}
        role="log"
        aria-label="Conversation"
        onScroll={(e) => {
          const el = e.currentTarget;
          atBottom.current = el.scrollHeight - el.scrollTop - el.clientHeight < 40;
        }}
      >
        {chat.items.length === 0 && (
          <p className="hint">{live && !state.ready ? `Starting ${agent}...` : "No messages yet."}</p>
        )}
        {chat.items.map((it) => (
          <ChatItem key={it.id} item={it} agent={agent} live={live} busy={busy} onAnswer={answer} />
        ))}
        {live && state.working && !asking && (
          <p className="chat-working" role="status">
            {agent} is working...
          </p>
        )}
      </div>

      {live && (
        <form
          className="composer"
          aria-label={`Message ${agent}`}
          onSubmit={(e) => {
            e.preventDefault();
            void send();
          }}
        >
          <div className="composer-row">
            <div className="composer-box">
              {picking && (
                <ul className="commands" role="listbox" id={`chat-commands-${ws.id}`} aria-label="Commands">
                  {matches.map((c, i) => (
                    <li
                      key={c.name}
                      id={`chat-command-${ws.id}-${i}`}
                      role="option"
                      aria-selected={`chat-command-${ws.id}-${i}` === activeId}
                      onMouseDown={(e) => {
                        e.preventDefault();
                        pick(c);
                      }}
                    >
                      <code>/{c.name}</code>
                      {c.hint && <span className="command-hint"> {c.hint}</span>}
                      {c.description && <span className="hint">{c.description}</span>}
                    </li>
                  ))}
                </ul>
              )}
              <label>
                <span className="sr-only">Message to {agent}</span>
                <textarea
                  role="combobox"
                  aria-autocomplete="list"
                  aria-expanded={picking}
                  aria-controls={picking ? `chat-commands-${ws.id}` : undefined}
                  aria-activedescendant={activeId}
                  value={message}
                  onChange={(e) => change(e.target.value)}
                  onKeyDown={onKey}
                  rows={2}
                  placeholder={state.working ? `Wait for ${agent} to finish, or stop the turn` : `Reply to ${agent}`}
                />
              </label>
            </div>
            {state.working ? (
              <button type="button" onClick={() => void act(() => api.cancel(ws.id))} disabled={busy}>
                Stop turn
              </button>
            ) : (
              <button type="submit" className="primary" disabled={busy || !state.ready}>
                Send
              </button>
            )}
          </div>
          <div className="chat-pickers">
            {state.models && state.models.length > 1 && (
              <Picker
                label="Model"
                value={state.model}
                choices={state.models}
                disabled={busy || state.working}
                onPick={(id) => void act(() => api.model(ws.id, id))}
              />
            )}
            {state.modes && state.modes.length > 1 && (
              <Picker
                label="Mode"
                value={state.mode}
                choices={state.modes}
                disabled={busy}
                onPick={(id) => void act(() => api.mode(ws.id, id))}
              />
            )}
            <span className="hint">
              Enter sends, Shift+Enter adds a line.
              {state.commands?.length ? " Type / for commands." : ""}
            </span>
          </div>
        </form>
      )}
      {error && <p role="alert">{error}</p>}
    </section>
  );
}

function Picker(props: {
  label: string;
  value?: string;
  choices: { id: string; name: string; description?: string }[];
  disabled: boolean;
  onPick: (id: string) => void;
}) {
  return (
    <label className="inline">
      {props.label}
      <select value={props.value ?? ""} disabled={props.disabled} onChange={(e) => props.onPick(e.target.value)}>
        {props.choices.map((c) => (
          <option key={c.id} value={c.id} title={c.description}>
            {c.name}
          </option>
        ))}
      </select>
    </label>
  );
}

type ItemProps = {
  item: Item;
  agent: string;
  live: boolean;
  busy: boolean;
  onAnswer: (item: Item, option: Option) => void;
};

function ChatItem({ item, agent, live, busy, onAnswer }: ItemProps) {
  switch (item.kind) {
    case "user":
      return (
        <div className="msg msg-you">
          <span className="who">You</span>
          <p className="plain">{item.text}</p>
        </div>
      );
    case "agent":
      return (
        <div className="msg msg-agent">
          <Markdown text={item.text ?? ""} />
          {item.cut && <p className="hint">The rest of this message was too long to keep.</p>}
        </div>
      );
    case "thought":
      return (
        <details className="thought">
          <summary>Thinking</summary>
          <p className="plain">{item.text}</p>
        </details>
      );
    case "tool":
      return item.tool ? <ToolCall tool={item.tool} /> : null;
    case "plan":
      return (
        <div className="plan" aria-label="Plan">
          <span className="plan-head">Plan</span>
          <ul>
            {(item.plan ?? []).map((p, i) => (
              <li key={i} className={`plan-${p.status}`}>
                <span aria-hidden="true">{p.status === "completed" ? "✓" : p.status === "in_progress" ? "◐" : "○"}</span>{" "}
                {p.text}
                <span className="sr-only"> ({statusLabels[p.status] ?? p.status})</span>
              </li>
            ))}
          </ul>
        </div>
      );
    case "ask": {
      const ask = item.ask;
      if (!ask) return null;
      const chosen = ask.options.find((o) => o.id === ask.chosen);
      return (
        <div className={ask.chosen ? "ask ask-done" : "ask"} role="group" aria-label={`${agent} asks permission`}>
          <span className="ask-title">
            {agent} asks permission: <code>{ask.title}</code>
          </span>
          {ask.detail && <span className="hint">{ask.detail}</span>}
          {ask.chosen ? (
            <span className="hint">
              {ask.chosen === "cancelled"
                ? "Cancelled"
                : ask.auto
                  ? `Allowed by this workspace's permission mode: ${chosen?.name ?? ask.chosen}`
                  : `You chose: ${chosen?.name ?? ask.chosen}`}
            </span>
          ) : live ? (
            <div className="ask-options">
              {ask.options.map((o, i) => (
                <button
                  key={o.id}
                  type="button"
                  className={i === 0 && o.kind.startsWith("allow") ? "primary" : undefined}
                  disabled={busy}
                  onClick={() => onAnswer(item, o)}
                >
                  {o.name}
                </button>
              ))}
            </div>
          ) : (
            <span className="hint">The agent stopped before you answered.</span>
          )}
        </div>
      );
    }
    case "notice":
      return <p className="notice">{item.text}</p>;
    default:
      return null;
  }
}

function ToolCall({ tool }: { tool: Tool }) {
  const label = toolLabels[tool.kind] ?? "Tool";
  const status = statusLabels[tool.status] ?? tool.status;
  const added = (tool.diffs ?? []).reduce((n, d) => n + lineDiff(d.old, d.new).filter((l) => l.sign === "+").length, 0);
  const removed = (tool.diffs ?? []).reduce((n, d) => n + lineDiff(d.old, d.new).filter((l) => l.sign === "-").length, 0);
  const hasBody = (tool.diffs?.length ?? 0) > 0 || !!tool.output;
  const head = (
    <>
      <span className="tool-kind">{label}</span> <span className="tool-title">{tool.title || tool.paths?.join(", ")}</span>
      {(tool.diffs?.length ?? 0) > 0 && (
        <>
          {" "}
          <span className="add">+{added}</span> <span className="del">-{removed}</span>
        </>
      )}
      {tool.outside && <span className="chip chip-failed">Outside the worktree</span>}
      <span className={`tool-status tool-${tool.status}`}>{status}</span>
    </>
  );
  if (!hasBody) return <div className="tool">{head}</div>;
  return (
    <details className="tool" open={tool.kind === "edit" || tool.status === "failed"}>
      <summary>{head}</summary>
      {(tool.diffs ?? []).map((d, i) => (
        <DiffBlock key={i} diff={d} />
      ))}
      {tool.output && <pre className="tool-output">{tool.output}</pre>}
    </details>
  );
}

function DiffBlock({ diff }: { diff: Diff }) {
  return (
    <div className="tool-diff">
      <code>{diff.newFile ? `${diff.path} (new file)` : diff.path}</code>
      <pre className="patch">
        {lineDiff(diff.old, diff.new).map((l, i) => (
          <span key={i} className={l.sign === "+" ? "add" : l.sign === "-" ? "del" : undefined}>
            {l.sign}
            {l.text}
          </span>
        ))}
      </pre>
    </div>
  );
}
