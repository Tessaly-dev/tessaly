// SPDX-License-Identifier: Apache-2.0
import { useRef, useState, type FormEvent, type KeyboardEvent, type MutableRefObject, type ReactNode } from "react";
import { ChatView } from "./ChatView";
import { chatApi as defaultChatApi, type ChatApi } from "./chatSession";
import { Screen } from "./Screen";
import { Terminal } from "./Terminal";
import { pick, recall, remember } from "./remember";
import type { Agent, Workspace, WorkspacesApi } from "./workspaces";

type Props = {
  ws: Workspace;
  agents: Agent[];
  api: WorkspacesApi;
  onChange: () => Promise<void>;
  // terminal renders the live terminal, and screen the same terminal as
  // plain text. chat renders a chat agent's conversation. Tests pass
  // stand-ins.
  terminal?: (props: TerminalProps) => ReactNode;
  screen?: (props: TerminalProps) => ReactNode;
  chat?: (props: ChatProps) => ReactNode;
  chatApi?: ChatApi;
  // confirm asks for a fresh passkey check when you have a passkey.
  confirm?: () => Promise<void>;
  // onSetUpAgents opens Settings, where agents are added.
  onSetUpAgents?: () => void;
};

type ChatProps = { ws: Workspace; api: ChatApi; confirm?: () => Promise<void>; onChange?: () => void };

// View is how a terminal agent shows: as text with a message box, or as the
// live terminal. Chat agents always show as a chat.
type View = "chat" | "terminal";

const sharedChatApi = defaultChatApi();

type Input = MutableRefObject<((text: string) => void) | null>;
type TerminalProps = { workspaceId: number; session: string; onClose: () => void; input: Input };

// Quick replies cover the questions agents ask most.
const quickReplies = ["y", "n", "continue"];

// AgentPanel shows a workspace's agent. A chat agent shows as a chat. A
// terminal agent shows as text with a message box, or as the live terminal,
// which you pick with the Chat and Terminal switch. When no agent runs, it
// starts a new run with a task.
export function AgentPanel({
  ws,
  agents,
  api,
  onChange,
  terminal = (p) => <Terminal {...p} />,
  screen = (p) => <Screen {...p} />,
  chat = (p) => <ChatView {...p} />,
  chatApi = sharedChatApi,
  confirm,
  onSetUpAgents,
}: Props) {
  const input: Input = useRef(null);
  const [view, setView] = useState<View>(recall("view") === "terminal" ? "terminal" : "chat");
  const [agent, setAgent] = useState("");
  const [task, setTask] = useState("");
  const [message, setMessage] = useState("");
  const [error, setError] = useState<string | null>(null);
  const running = ws.state === "running";
  const chosen = agents.find((a) => a.name === agent) ?? pick(agents, "agent");

  async function run(action: () => Promise<unknown>) {
    setError(null);
    try {
      await action();
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : String(err));
    }
    await onChange();
  }

  function start(e: FormEvent) {
    e.preventDefault();
    if (!chosen) return;
    remember("agent", chosen.name);
    void run(async () => {
      await api.start(ws.id, chosen.name, task);
      setTask("");
    });
  }

  function send(text: string) {
    if (!text.trim() || !input.current) return;
    input.current(text);
    setMessage("");
  }

  // Enter sends, Shift+Enter starts a new line, as in chat apps.
  function onKey(e: KeyboardEvent<HTMLTextAreaElement>) {
    if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
      e.preventDefault();
      send(message);
    }
  }

  function choose(v: View) {
    setView(v);
    remember("view", v);
  }

  const termProps = {
    workspaceId: ws.id,
    // The session key changes when the agent starts or stops, so the view
    // reconnects and shows the new run or the transcript.
    session: `${ws.state}-${ws.agent ?? ""}`,
    onClose: () => void onChange(),
    input,
  };

  return (
    <section aria-label="Agent" className="agent">
      {ws.chat && ws.agent && chat({ ws, api: chatApi, confirm, onChange: () => void onChange() })}

      {!ws.chat && (running || ws.agent) && (
        <>
          <div className="view-switch" role="group" aria-label="View">
            {(["chat", "terminal"] as const).map((v) => (
              <button key={v} type="button" aria-pressed={view === v} onClick={() => choose(v)}>
                {v === "chat" ? "Chat" : "Terminal"}
              </button>
            ))}
          </div>
          {view === "chat" && (
            <p className="hint screen-note">
              {ws.agent ?? "This agent"} has no chat connection, so this shows its screen as text. Switch to Terminal
              for colours, keys and full control.
            </p>
          )}
          <div className={view === "terminal" ? "term-box" : "screen-box"}>
            {view === "terminal" ? terminal(termProps) : screen(termProps)}
          </div>
        </>
      )}

      {running && !ws.chat ? (
        <>
          {ws.waiting && (
            <p className="waiting" role="status">
              {ws.agent ?? "The agent"} is probably waiting for your reply. Type it below.
            </p>
          )}
          <form
            className="composer"
            aria-label="Message the agent"
            onSubmit={(e) => {
              e.preventDefault();
              send(message);
            }}
          >
            <div className="quick" role="group" aria-label="Quick replies">
              {quickReplies.map((q) => (
                <button key={q} type="button" onClick={() => send(q)}>
                  {q}
                </button>
              ))}
            </div>
            <div className="composer-row">
              <label>
                <span className="sr-only">Message to {ws.agent ?? "the agent"}</span>
                <textarea
                  value={message}
                  onChange={(e) => setMessage(e.target.value)}
                  onKeyDown={onKey}
                  rows={2}
                  placeholder={`Reply to ${ws.agent ?? "the agent"}, or give it a new instruction`}
                />
              </label>
              <button type="submit" className="primary">
                Send
              </button>
            </div>
            <p className="hint">
              {view === "terminal"
                ? "Enter sends, Shift+Enter adds a line. Keys like Ctrl+C work when you click the terminal."
                : "Enter sends, Shift+Enter adds a line. Your message goes to the agent as typed keys."}
            </p>
          </form>
        </>
      ) : running ? null : (
        <>
          {ws.exitCode !== undefined && <p className="hint">Last run exited with code {ws.exitCode}.</p>}
          {agents.length === 0 ? (
            <p className="hint">
              No agents set up yet.{" "}
              {onSetUpAgents ? (
                <button type="button" onClick={onSetUpAgents}>
                  Set up an agent
                </button>
              ) : (
                "Add one in Settings."
              )}
            </p>
          ) : (
            <form className="start" onSubmit={start} aria-label="Start the agent">
              <label>
                {ws.agent ? "What should the agent do next?" : "What should the agent do?"}
                <textarea
                  value={task}
                  onChange={(e) => setTask(e.target.value)}
                  rows={3}
                  placeholder="Fix the login redirect loop and add a test for it"
                />
              </label>
              <div className="row-end">
                {agents.length > 1 && (
                  <label className="inline">
                    Agent
                    <select value={chosen?.name} onChange={(e) => setAgent(e.target.value)}>
                      {agents.map((a) => (
                        <option key={a.name} value={a.name}>
                          {a.name}
                        </option>
                      ))}
                    </select>
                  </label>
                )}
                <button type="submit" className="primary">
                  Start agent
                </button>
              </div>
            </form>
          )}
        </>
      )}
      {error && <p role="alert">{error}</p>}
    </section>
  );
}
