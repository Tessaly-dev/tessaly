// SPDX-License-Identifier: Apache-2.0
import { useCallback, useEffect, useState } from "react";
import { fetchActivity, label, mergeEntries, restoreCheckpoint, timeOf, type Entry } from "./activityApi";
import { pollMs } from "./useWorkspaces";

type Props = {
  workspaceId: number;
  // running blocks restores: the agent could write files during one.
  running: boolean;
  onChange?: () => Promise<void> | void;
  load?: typeof fetchActivity;
  restore?: typeof restoreCheckpoint;
};

// Activity shows what happened in a workspace, newest first, and lets you
// roll its files back to a checkpoint. It reloads every pollMs while open.
export function Activity({ workspaceId, running, onChange, load = fetchActivity, restore = restoreCheckpoint }: Props) {
  const [entries, setEntries] = useState<Entry[]>([]);
  const [more, setMore] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [asking, setAsking] = useState<number | null>(null);
  const [busy, setBusy] = useState(false);
  const [undo, setUndo] = useState<number | null>(null);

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

  async function doRestore(cp: number) {
    setBusy(true);
    setError(null);
    try {
      const saved = await restore(workspaceId, cp);
      setUndo(saved.id);
      setAsking(null);
      await onChange?.();
      await refresh();
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : String(err));
    }
    setBusy(false);
  }

  return (
    <section aria-label="Activity" className="activity">
      {error && <p role="alert">{error}</p>}
      {undo !== null && (
        <p className="notice" role="status">
          Files restored. Checkpoint {undo} holds the files from before.{" "}
          <button type="button" className="link" disabled={busy || running} onClick={() => void doRestore(undo)}>
            Undo restore
          </button>
        </p>
      )}
      {entries.length === 0 && !error && <p className="hint">Nothing has happened here yet.</p>}
      <ol className="timeline">
        {entries.map((e) => {
          const cp = e.kind === "checkpoint.taken" ? Number(e.data?.checkpoint) : NaN;
          return (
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
                {Number.isInteger(cp) && cp > 0 && asking !== cp && (
                  <button
                    type="button"
                    className="link"
                    disabled={running || busy}
                    title={running ? "Stop the agent first" : undefined}
                    onClick={() => setAsking(cp)}
                  >
                    Restore
                  </button>
                )}
                {asking === cp && (
                  <div className="confirm" role="group" aria-label={`Restore checkpoint ${cp}`}>
                    <p>
                      Put the files back as they were at checkpoint {cp}? Tessaly saves your current files as a new
                      checkpoint first, so you can undo this. Commits and ignored files stay as they are.
                    </p>
                    <button type="button" className="primary" disabled={busy} onClick={() => void doRestore(cp)}>
                      {busy ? "Restoring..." : "Restore files"}
                    </button>{" "}
                    <button type="button" disabled={busy} onClick={() => setAsking(null)}>
                      Cancel
                    </button>
                  </div>
                )}
              </div>
            </li>
          );
        })}
      </ol>
      {more && (
        <button type="button" onClick={() => void older()}>
          Show older
        </button>
      )}
    </section>
  );
}
