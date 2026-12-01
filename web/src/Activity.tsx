// SPDX-License-Identifier: Apache-2.0
import { useCallback, useEffect, useState } from "react";
import { fetchActivity, label, mergeEntries, timeOf, type Entry } from "./activityApi";
import { pollMs } from "./useWorkspaces";

type Props = {
  workspaceId: number;
  load?: typeof fetchActivity;
};

// Activity shows what happened in a workspace, newest first. It reloads
// every pollMs while open.
export function Activity({ workspaceId, load = fetchActivity }: Props) {
  const [entries, setEntries] = useState<Entry[]>([]);
  const [more, setMore] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const refresh = useCallback(async () => {
    try {
      const fresh = await load(workspaceId);
      setEntries((list) => {
        if (list.length === 0) setMore(fresh.length >= 100);
        return mergeEntries(list, fresh);
      });
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : String(err));
    }
  }, [workspaceId, load]);

  useEffect(() => {
    void refresh();
    const timer = setInterval(() => void refresh(), pollMs);
    return () => clearInterval(timer);
  }, [refresh]);

  async function older() {
    const last = entries[entries.length - 1];
    if (!last) return;
    try {
      const page = await load(workspaceId, last.id);
      setMore(page.length >= 100);
      setEntries((list) => mergeEntries(list, page));
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : String(err));
    }
  }

  return (
    <section aria-label="Activity" className="activity">
      {error && <p role="alert">{error}</p>}
      {entries.length === 0 && !error && <p className="hint">Nothing has happened here yet.</p>}
      <ol className="timeline">
        {entries.map((e) => (
          <li key={e.id} className={`event event-${e.kind.split(".")[0]}`}>
            <time dateTime={e.at} className="muted">
              {timeOf(e.at)}
            </time>
            <div className="event-body">
              <strong>{label(e.kind)}</strong> <span>{e.summary}</span>
              {e.data?.prompt && <q className="muted">{e.data.prompt}</q>}
              {e.data?.url && (
                <a href={e.data.url} target="_blank" rel="noreferrer noopener">
                  Open
                </a>
              )}
            </div>
          </li>
        ))}
      </ol>
      {more && (
        <button type="button" onClick={() => void older()}>
          Show older
        </button>
      )}
    </section>
  );
}
