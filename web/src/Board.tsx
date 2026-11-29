// SPDX-License-Identifier: Apache-2.0
import { groupForBoard, reason } from "./attention";
import { titleFromSlug } from "./shipApi";
import type { Repo } from "./reposApi";
import type { Workspace } from "./workspaces";
import { CheckDot } from "./CheckDot";

type Props = {
  list: Workspace[] | null;
  repos: Repo[];
  // onOpen shows the workspace.
  onOpen: (id: number) => void;
};

// Board shows every workspace as a card in the column of its stage, for an
// overview of all tasks at once.
export function Board({ list, repos, onOpen }: Props) {
  const repoName = (id: number) => repos.find((r) => r.id === id)?.name ?? `repo ${id}`;
  return (
    <div className="board">
      {groupForBoard(list ?? []).map((c) => (
        <section key={c.key} aria-label={c.title} className={`column group-${c.key}`}>
          <h2>
            {c.title} <span className="count">{c.items.length}</span>
          </h2>
          <ul>
            {c.items.map((w) => (
              <li key={w.id}>
                {w.state === "archived" ? (
                  <div className="card-item">
                    <strong>{titleFromSlug(w.slug)}</strong>
                    <span className="row-meta">
                      {repoName(w.repoId)} · <code>{w.branch}</code>
                    </span>
                  </div>
                ) : (
                  <button type="button" className="card-item" onClick={() => onOpen(w.id)}>
                    <span className={`bar dot-${c.key}`} aria-hidden="true" />
                    <strong>{titleFromSlug(w.slug)}</strong>
                    <span className="row-meta">
                      {repoName(w.repoId)}
                      {w.agent && ` · ${w.agent}`}
                      <CheckDot ws={w} />
                    </span>
                    <span className="row-reason">{reason(w)}</span>
                  </button>
                )}
              </li>
            ))}
          </ul>
        </section>
      ))}
    </div>
  );
}
