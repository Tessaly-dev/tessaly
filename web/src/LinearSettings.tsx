// SPDX-License-Identifier: Apache-2.0
import { useEffect, useState, type FormEvent } from "react";
import type { IssuesApi, LinearStatus } from "./issuesApi";
import { confirmFresh, type PasskeyApi } from "./passkey";

// LinearSettings turns the built-in Linear extension on or off, picks a
// team and saves the API key. The key is write-only: the daemon only says
// whether one is saved.
export function LinearSettings({ api, passkeys }: { api: IssuesApi; passkeys: PasskeyApi }) {
  const [status, setStatus] = useState<LinearStatus | null>(null);
  const [team, setTeam] = useState("");
  const [key, setKey] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    api.linear().then(
      (s) => {
        setStatus(s);
        setTeam(s.team);
      },
      (err: unknown) => setError(err instanceof Error ? err.message : String(err)),
    );
  }, [api]);

  async function run(change: () => Promise<LinearStatus>, done: string, fresh = true, shown?: LinearStatus) {
    // Show the switch moved at once, and put it back if saving fails.
    const before = status;
    if (shown) setStatus(shown);
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      if (fresh) await confirmFresh(passkeys);
      const s = await change();
      setStatus(s);
      setTeam(s.team);
      setNotice(done);
    } catch (err: unknown) {
      if (shown) setStatus(before);
      setError(err instanceof Error ? err.message : String(err));
    }
    setBusy(false);
  }

  function saveTeam(e: FormEvent) {
    e.preventDefault();
    void run(() => api.setLinear(status?.enabled ?? false, team.trim()), "Team saved.");
  }

  function saveKey(e: FormEvent) {
    e.preventDefault();
    const k = key.trim();
    setKey("");
    void run(() => api.setLinearKey(k), "API key saved.");
  }

  return (
    <section aria-labelledby="ext-title">
      <h2 id="ext-title">Extensions</h2>
      <p className="hint">Built-in extensions ship with Tessaly and are off until you turn them on.</p>
      <div className="card pad ext" role="group" aria-label="Linear">
        <h3>Linear</h3>
        <p className="hint">Start a workspace from a Linear issue. Tessaly only reads issues, with your personal API key.</p>
        <label className="toggle">
          <input
            type="checkbox"
            checked={status?.enabled ?? false}
            disabled={status === null || busy}
            onChange={(e) => {
              const on = e.target.checked;
              if (!status) return;
              void run(() => api.setLinear(on, status.team), on ? "Linear is on." : "Linear is off.", true, { ...status, enabled: on });
            }}
          />
          Turn on Linear issues
        </label>
        {status?.enabled && (
          <>
            <form onSubmit={saveKey} className="ext-row">
              <label>
                API key
                <input
                  type="password"
                  autoComplete="off"
                  value={key}
                  onChange={(e) => setKey(e.target.value)}
                  placeholder={status.hasKey ? "Saved. Paste a new key to replace it" : "lin_api_..."}
                  maxLength={200}
                />
              </label>
              <button type="submit" disabled={busy || !key.trim()}>
                Save key
              </button>
              {status.hasKey && (
                <button type="button" className="ghost" disabled={busy} onClick={() => void run(api.removeLinearKey, "API key removed.", false)}>
                  Remove key
                </button>
              )}
            </form>
            <p className="hint">
              Create a key under Settings, Security and access in Linear. Give it read access only. Tessaly never shows it again.
            </p>
            <form onSubmit={saveTeam} className="ext-row">
              <label>
                Team key (optional)
                <input value={team} onChange={(e) => setTeam(e.target.value)} placeholder="ENG" maxLength={10} />
              </label>
              <button type="submit" disabled={busy}>
                Save team
              </button>
            </form>
            <p className="hint">With a team key, the issue list shows only that team's issues. Without one, it shows every team you can see.</p>
          </>
        )}
        {notice && <p role="status">{notice}</p>}
        {error && <p role="alert">{error}</p>}
      </div>
    </section>
  );
}
