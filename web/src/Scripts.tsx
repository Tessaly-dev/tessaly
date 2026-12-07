// SPDX-License-Identifier: Apache-2.0
import { useCallback, useEffect, useState, type FormEvent } from "react";
import { scriptNames, scriptsApi, type Scripts as ScriptsMap, type ScriptsApi, type ScriptsView } from "./scriptsApi";
import { Terminal } from "./Terminal";
import type { Workspace } from "./workspaces";

const defaultApi = scriptsApi();

// hints say what each script is for, in the editor.
const hints: ScriptsMap = {
  setup: "Runs when a workspace is created, such as installing dependencies.",
  dev: "Starts your app, such as a dev server.",
  test: "Runs your tests.",
  cleanup: "Tidies up, such as stopping containers, before you archive.",
};

type Props = {
  ws: Workspace;
  repo: string;
  onChange: () => Promise<void>;
  // confirm asks for a fresh passkey check when you have a passkey.
  confirm?: () => Promise<void>;
  api?: ScriptsApi;
};

// Scripts runs the repo's setup, dev, test and cleanup scripts in a
// workspace, and edits them. Scripts come from the repo, so they run only
// once you trust them, and again after any change.
export function Scripts({ ws, repo, onChange, confirm, api = defaultApi }: Props) {
  const [view, setView] = useState<ScriptsView | null>(null);
  const [form, setForm] = useState<ScriptsMap | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const load = useCallback(async () => {
    try {
      setView(await api.get(ws.repoId));
    } catch (err: unknown) {
      setError(errorText(err));
    }
  }, [api, ws.repoId]);

  useEffect(() => {
    void load();
  }, [load]);

  async function act(action: () => Promise<unknown>) {
    setBusy(true);
    setError(null);
    try {
      await action();
    } catch (err: unknown) {
      setError(errorText(err));
    }
    setBusy(false);
    await onChange();
  }

  function save(e: FormEvent) {
    e.preventDefault();
    if (!form) return;
    void act(async () => {
      await confirm?.();
      setView(await api.save(ws.repoId, form));
      setForm(null);
    });
  }

  const s = ws.script;
  const running = Boolean(s?.running);

  if (form) {
    return (
      <form className="card pad scripts" onSubmit={save} aria-label="Edit scripts">
        <p className="muted">
          Saved as <code>.tessaly/scripts.toml</code> in {repo}. Commit it to share the scripts. Each runs with{" "}
          <code>sh</code> in the workspace folder, and <code>$TESSALY_REPO_PATH</code> names the repository folder.
        </p>
        {scriptNames.map((name) => (
          <label key={name}>
            {cap(name)}
            <textarea
              value={form[name]}
              onChange={(e) => setForm({ ...form, [name]: e.target.value })}
              rows={name === "setup" ? 3 : 2}
              spellCheck={false}
              placeholder={name === "setup" ? "pnpm install" : ""}
            />
            <span className="hint">{hints[name]}</span>
          </label>
        ))}
        <div className="actions">
          <button type="submit" className="primary" disabled={busy}>
            Save scripts
          </button>
          <button type="button" onClick={() => setForm(null)}>
            Cancel
          </button>
        </div>
        {error && <p role="alert">{error}</p>}
      </form>
    );
  }

  const edit = () => setForm(view?.exists && !view.error ? { ...view.scripts } : { setup: "", dev: "", test: "", cleanup: "" });

  return (
    <section className="card pad scripts" aria-label="Scripts">
      {view === null && !error && <p>Loading...</p>}
      {view && !view.exists && (
        <>
          <p>
            This repository has no scripts yet. A setup script gets each new workspace ready, such as installing
            dependencies. Dev, test and cleanup scripts get buttons here.
          </p>
          <button type="button" className="primary" onClick={edit}>
            Add scripts
          </button>
        </>
      )}
      {view?.error && (
        <>
          <p role="alert">{view.error}</p>
          <button type="button" onClick={edit}>
            Edit scripts
          </button>
        </>
      )}
      {view?.exists && !view.error && !view.trusted && (
        <>
          <p>
            Review these scripts before Tessaly runs them. They come from the repository, so anyone who can change it
            can change them. You trust this exact version: any change asks again.
          </p>
          <pre className="scripts-file">{view.content}</pre>
          <div className="actions">
            <button
              type="button"
              className="primary"
              disabled={busy}
              onClick={() =>
                void act(async () => {
                  await confirm?.();
                  setView(await api.trust(ws.repoId, view.hash));
                })
              }
            >
              Trust these scripts
            </button>
            <button type="button" onClick={edit}>
              Edit scripts
            </button>
          </div>
        </>
      )}
      {view?.exists && !view.error && view.trusted && (
        <>
          <div className="actions">
            {scriptNames
              .filter((name) => view.scripts[name])
              .map((name) => (
                <button
                  key={name}
                  type="button"
                  disabled={busy || running}
                  onClick={() => void act(() => api.run(ws.id, name))}
                >
                  Run {name}
                </button>
              ))}
            {running && s && (
              <button type="button" disabled={busy} onClick={() => void act(() => api.stop(ws.id))}>
                Stop {s.name}
              </button>
            )}
            <button type="button" className="link" onClick={edit}>
              Edit scripts
            </button>
          </div>
        </>
      )}
      {s && (
        <p className="muted" aria-live="polite">
          {s.running ? `${cap(s.name)} is running.` : `${cap(s.name)} exited with code ${s.exitCode ?? "unknown"}.`}
          {s.queued && ` ${s.queued} starts when it ends.`}
        </p>
      )}
      {s && <Terminal workspaceId={ws.id} session={`${s.name}-${running}`} scripts />}
      {error && <p role="alert">{error}</p>}
    </section>
  );
}

function cap(s: string): string {
  return s.charAt(0).toUpperCase() + s.slice(1);
}

function errorText(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}
