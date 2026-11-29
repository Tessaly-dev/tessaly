// SPDX-License-Identifier: Apache-2.0
import { useRef, useState, type FormEvent, type KeyboardEvent, type MutableRefObject, type ReactNode } from "react";
import { Terminal } from "./Terminal";
import { pick, remember } from "./remember";
import type { Agent, Workspace, WorkspacesApi } from "./workspaces";

type Props = {
  ws: Workspace;
  agents: Agent[];
  api: WorkspacesApi;
  onChange: () => Promise<void>;
  // terminal renders the live terminal. Tests pass a stand-in.
  terminal?: (props: TerminalProps) => ReactNode;
  // onSetUpAgents opens Settings, where agents are added.
  onSetUpAgents?: () => void;
};

type Input = MutableRefObject<((text: string) => void) | null>;
type TerminalProps = { workspaceId: number; session: string; onClose: () => void; input: Input };

// Quick replies cover the questions agents ask most.
const quickReplies = ["y", "n", "continue"];

// AgentPanel shows a workspace's agent. While it runs, you talk to it with
// the message box, or by clicking the terminal and typing. Otherwise it
// starts a new run with a task.
export function AgentPanel({ ws, agents, api, onChange, terminal = (p) => <Terminal {...p} />, onSetUpAgents }: Props) {
  const input: Input = useRef(null);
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

  return (
    <section aria-label="Agent" className="agent">
      {(running || ws.agent) && (
        <div className="term-box">
          {
            // The session key changes when the agent starts or stops, so the
            // terminal reconnects and shows the new run or the transcript.
            terminal({
              workspaceId: ws.id,
              session: `${ws.state}-${ws.agent ?? ""}`,
              onClose: () => void onChange(),
              input,
            })
          }
        </div>
      )}

      {running ? (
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
              Enter sends, Shift+Enter adds a line. Keys like Ctrl+C work when you click the terminal.
            </p>
          </form>
        </>
      ) : (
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
