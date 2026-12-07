// SPDX-License-Identifier: Apache-2.0
import { useEffect, useState, type KeyboardEvent } from "react";
import type { ListPulls, Pull } from "./reposApi";

type Props = {
  repoId: number;
  list: ListPulls;
  onPick: (pull: Pull) => void;
  onClose: () => void;
};

// PullPicker lists the repo's open pull requests, with a search. It is not
// a form, since it sits inside the new workspace form, so Enter in the
// search box searches.
export function PullPicker({ repoId, list, onPick, onClose }: Props) {
  const [query, setQuery] = useState("");
  const [pulls, setPulls] = useState<Pull[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  async function search(q: string) {
    setBusy(true);
    setError(null);
    try {
      setPulls(await list(repoId, q));
    } catch (err: unknown) {
      setPulls(null);
      setError(err instanceof Error ? err.message : String(err));
    }
    setBusy(false);
  }

  useEffect(() => {
    setQuery("");
    void search("");
    // Load again only when the repository changes.
  }, [repoId]);

  function onKey(e: KeyboardEvent<HTMLInputElement>) {
    if (e.key === "Enter") {
      e.preventDefault();
      void search(query);
    }
  }

  return (
    <div className="issue-picker" role="group" aria-label="Open pull requests">
      <div className="issue-search">
        <input
          type="search"
          aria-label="Search pull requests"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          onKeyDown={onKey}
          placeholder="Search pull requests"
          maxLength={200}
        />
        <button type="button" disabled={busy} onClick={() => void search(query)}>
          Search
        </button>
        <button type="button" className="ghost" onClick={onClose}>
          Close
        </button>
      </div>
      {error && <p role="alert">{error}</p>}
      {pulls && pulls.length === 0 && <p className="hint">No open pull requests found.</p>}
      {pulls && pulls.length > 0 && (
        <ul className="issue-list">
          {pulls.map((p) => (
            <li key={p.number}>
              <button type="button" className="issue-row" onClick={() => onPick(p)}>
                <span className="muted">#{p.number}</span> {p.title}
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
