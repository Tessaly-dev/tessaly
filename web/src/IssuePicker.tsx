// SPDX-License-Identifier: Apache-2.0
import { useEffect, useState, type KeyboardEvent } from "react";
import type { Issue, IssueDetail, IssuesApi, Source } from "./issuesApi";

type Props = {
  repoId: number;
  // linear shows a choice between the repo's GitHub issues and Linear.
  linear: boolean;
  api: IssuesApi;
  onPick: (issue: IssueDetail) => void;
  onClose: () => void;
};

// IssuePicker lists the repo's open issues, with a search, and reads the
// one you pick. It is not a form, since it sits inside the new workspace
// form, so Enter in the search box searches.
export function IssuePicker({ repoId, linear, api, onPick, onClose }: Props) {
  const [source, setSource] = useState<Source>("github");
  const [query, setQuery] = useState("");
  const [issues, setIssues] = useState<Issue[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  async function search(q: string) {
    setBusy(true);
    setError(null);
    try {
      setIssues(await api.list(source, repoId, q));
    } catch (err: unknown) {
      setIssues(null);
      setError(err instanceof Error ? err.message : String(err));
    }
    setBusy(false);
  }

  async function pick(ref: string) {
    setBusy(true);
    setError(null);
    try {
      onPick(await api.get(source, repoId, ref));
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : String(err));
    }
    setBusy(false);
  }

  useEffect(() => {
    setQuery("");
    void search("");
    // Load again only when the repository or the source changes.
  }, [repoId, source]);

  function onKey(e: KeyboardEvent<HTMLInputElement>) {
    if (e.key === "Enter") {
      e.preventDefault();
      void search(query);
    }
  }

  return (
    <div className="issue-picker" role="group" aria-label="Open issues">
      {linear && (
        <div className="choices" role="radiogroup" aria-label="Issues from">
          {(["github", "linear"] as const).map((s) => (
            <label key={s} className={s === source ? "choice on" : "choice"}>
              <input type="radio" name="issue-source" value={s} checked={s === source} onChange={() => setSource(s)} />
              {s === "github" ? "GitHub" : "Linear"}
            </label>
          ))}
        </div>
      )}
      <div className="issue-search">
        <input
          type="search"
          aria-label="Search issues"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          onKeyDown={onKey}
          placeholder={source === "linear" ? "Search, or type an issue key such as ENG-12" : "Search, or type an issue number"}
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
      {issues && issues.length === 0 && <p className="hint">No open issues found.</p>}
      {issues && issues.length > 0 && (
        <ul className="issue-list">
          {issues.map((is) => (
            <li key={is.ref}>
              <button type="button" className="issue-row" disabled={busy} onClick={() => void pick(is.ref)}>
                <span className="muted">{is.label}</span> {is.title}
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
