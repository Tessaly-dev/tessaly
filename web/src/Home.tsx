// SPDX-License-Identifier: Apache-2.0
import { useState } from "react";
import { Board } from "./Board";
import { CheckDot } from "./CheckDot";
import { FirstRun } from "./FirstRun";
import { attention, groupForHome, nextStep, reason, type Attention, type WorkspaceTab } from "./attention";
import { titleFromSlug } from "./shipApi";
import type { Repo } from "./reposApi";
import type { Agent, Workspace, WorkspacesApi } from "./workspaces";

export type HomeMode = "list" | "board";

type Props = {
  list: Workspace[] | null;
  repos: Repo[];
  agents: Agent[];
  api: WorkspacesApi;
  refresh: () => Promise<void>;
  mode: HomeMode;
  onMode: (mode: HomeMode) => void;
  // onOpen shows a workspace on the given tab.
  onOpen: (id: number, tab: WorkspaceTab) => void;
  onNew: () => void;
  onAddRepo: () => void;
  onSetUpAgents: () => void;
};

// needsYou counts the workspaces that wait on you: a reply, a review or a
// failed run.
export function needsYou(list: Workspace[]): number {
  return list.filter((w) => ["input", "review", "failed"].includes(attention(w))).length;
}

const stats: { key: Attention; label: string }[] = [
  { key: "input", label: "Waiting for you" },
  { key: "review", label: "Ready to review" },
  { key: "running", label: "Working" },
  { key: "failed", label: "Failed" },
];

// Home lists work by what needs you, most urgent first, each with the one
// action that moves it on. The board shows the same work by stage.
export function Home({ list, repos, agents, api, refresh, mode, onMode, onOpen, onNew, onAddRepo, onSetUpAgents }: Props) {
  const [error, setError] = useState<string | null>(null);
  const repoName = (id: number) => repos.find((r) => r.id === id)?.name ?? `repo ${id}`;

  if (list === null) return <p className="hint">Loading...</p>;
  if (list.length === 0)
    return (
      <FirstRun hasAgents={agents.length > 0} hasRepos={repos.length > 0} onSetUpAgents={onSetUpAgents} onAddRepo={onAddRepo} onNew={onNew} />
    );

  const groups = groupForHome(list);
  const working = list.filter((w) => attention(w) === "running").length;
  const canResume = (ws: Workspace) =>
    ws.state === "exited" && ws.ended === "interrupted" && (agents.find((a) => a.name === ws.agent)?.resume?.length ?? 0) > 0;

  async function resume(ws: Workspace) {
    setError(null);
    try {
      await api.resume(ws.id);
      onOpen(ws.id, "agent");
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : String(err));
    }
    await refresh();
  }

  return (
    <div className="page">
      <header className="page-head">
        <div className="page-title">
          <h1>{mode === "list" ? "Needs you" : "All work"}</h1>
          <p className="muted">
            {needsYou(list)} need you. {working} working.
          </p>
        </div>
        <div className="seg" role="group" aria-label="View">
          <button type="button" aria-pressed={mode === "list"} onClick={() => onMode("list")}>
            List
          </button>
          <button type="button" aria-pressed={mode === "board"} onClick={() => onMode("board")}>
            Board
          </button>
        </div>
      </header>
      {error && <p role="alert">{error}</p>}
      <dl className="stats">
        {stats.map((st) => (
          <div key={st.key} className={`stat stat-${st.key}`}>
            <dt>{st.label}</dt>
            <dd>{list.filter((w) => attention(w) === st.key).length}</dd>
          </div>
        ))}
      </dl>

      {mode === "board" ? (
        <Board list={list} repos={repos} onOpen={(id) => onOpen(id, "agent")} />
      ) : (
        <div className="groups">
          {groups.length === 0 && <p className="hint">Nothing needs you. Archived work shows on the board.</p>}
          {groups.map((g) => (
            <section key={g.key} aria-labelledby={`group-${g.key}`} className={`group group-${g.key}`}>
              <h2 id={`group-${g.key}`}>
                {g.title} <span className="count">{g.items.length}</span>
              </h2>
              <ul>
                {g.items.map((w) => {
                  const step = nextStep(w);
                  return (
                    <li key={w.id} className="row">
                      <span className={`dot dot-${g.key}`} aria-hidden="true" />
                      <div className="row-body">
                        <button type="button" className="row-title" onClick={() => onOpen(w.id, step?.tab ?? "agent")}>
                          {titleFromSlug(w.slug)}
                        </button>
                        <span className="row-meta">
                          {repoName(w.repoId)} · <code>{w.branch}</code>
                          {w.agent && ` · ${w.agent}`}
                        </span>
                        <CheckDot ws={w} />
                        <span className="row-reason">{reason(w)}</span>
                      </div>
                      {canResume(w) ? (
                        <button type="button" className="primary" onClick={() => void resume(w)} aria-label={`Resume ${w.slug}`}>
                          Resume
                        </button>
                      ) : (
                        step && (
                          <button
                            type="button"
                            className={step.primary ? "primary" : undefined}
                            onClick={() => onOpen(w.id, step.tab)}
                            aria-label={`${step.label}: ${w.slug}`}
                          >
                            {step.label}
                          </button>
                        )
                      )}
                    </li>
                  );
                })}
              </ul>
            </section>
          ))}
        </div>
      )}
    </div>
  );
}
