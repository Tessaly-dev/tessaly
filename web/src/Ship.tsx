// SPDX-License-Identifier: Apache-2.0
import { useState, type FormEvent } from "react";
import { prLabel, ship as shipApi, titleFromSlug } from "./shipApi";
import type { Check, ChecksSummary, Workspace } from "./workspaces";

type Props = {
  ws: Workspace;
  onChange: () => Promise<void>;
  ship?: (id: number, title: string, body: string) => Promise<Workspace>;
};

// Ship opens a pull request from the workspace's branch. Once one is open,
// it commits and pushes new changes to it.
export function Ship({ ws, onChange, ship = shipApi }: Props) {
  const [title, setTitle] = useState(() => titleFromSlug(ws.slug));
  const [body, setBody] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [done, setDone] = useState<string | null>(null);
  const open = Boolean(ws.prUrl);

  async function submit(e: FormEvent) {
    e.preventDefault();
    setBusy(true);
    setError(null);
    setDone(null);
    try {
      await ship(ws.id, title, body);
      setDone(open ? "Pushed to the pull request." : "Pull request opened.");
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : String(err));
    }
    setBusy(false);
    await onChange();
  }

  if (ws.state === "running") {
    return (
      <section aria-label="Pull request" className="ship">
        {ws.prUrl && <PRLink url={ws.prUrl} />}
        {ws.prUrl && ws.checks && <Checks summary={ws.checks} />}
        <p className="hint">Stop the agent to ship its changes.</p>
      </section>
    );
  }

  return (
    <section aria-label="Pull request" className="ship">
      {ws.prUrl && <PRLink url={ws.prUrl} />}
      {ws.prUrl && ws.checks && <Checks summary={ws.checks} />}
      <form onSubmit={submit}>
        <label>
          {open ? "Commit message" : "Title"}
          <input value={title} onChange={(e) => setTitle(e.target.value)} maxLength={256} required />
        </label>
        {!open && (
          <label>
            Description
            <textarea value={body} onChange={(e) => setBody(e.target.value)} rows={4} />
          </label>
        )}
        <p className="hint">
          {open
            ? "Commits any changes and pushes them to the pull request."
            : `Commits any changes, pushes ${ws.branch} and opens a pull request with gh.`}
        </p>
        <button type="submit" className="primary" disabled={busy}>
          {busy ? "Shipping..." : open ? "Push changes" : "Open pull request"}
        </button>
      </form>
      {done && <p role="status">{done}</p>}
      {error && <p role="alert">{error}</p>}
    </section>
  );
}

const bucketText: Record<Check["bucket"], string> = {
  pass: "Passed",
  fail: "Failed",
  pending: "Running",
  skipping: "Skipped",
  cancel: "Cancelled",
};

const stateText = { pass: "All checks passed", fail: "Some checks failed", pending: "Checks are running", none: "No checks" };

// Checks lists the pull request's CI checks, worst first.
function Checks({ summary }: { summary: ChecksSummary }) {
  const order: Check["bucket"][] = ["fail", "cancel", "pending", "pass", "skipping"];
  const list = [...(summary.checks ?? [])].sort((a, b) => order.indexOf(a.bucket) - order.indexOf(b.bucket));
  return (
    <section className="checks" aria-label="Checks">
      {summary.state && <p className={`checks-state checks-${summary.state}`}>{stateText[summary.state]}</p>}
      {summary.error && <p className="hint">Could not update the checks: {summary.error}</p>}
      {list.length > 0 && (
        <ul>
          {list.map((c, i) => (
            <li key={`${i}-${c.name}`} className={`check check-${c.bucket}`}>
              <span className="check-bucket">{bucketText[c.bucket]}</span>{" "}
              {c.link ? (
                <a href={c.link} target="_blank" rel="noopener noreferrer">
                  {c.name}
                </a>
              ) : (
                c.name
              )}
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}

function PRLink({ url }: { url: string }) {
  return (
    <p>
      Pull request{" "}
      <a href={url} target="_blank" rel="noopener noreferrer">
        {prLabel(url)}
      </a>
    </p>
  );
}
