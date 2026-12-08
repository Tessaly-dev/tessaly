// SPDX-License-Identifier: Apache-2.0
import { useState } from "react";
import { Activity } from "./Activity";
import { AgentPanel } from "./AgentPanel";
import { Changes } from "./Changes";
import { ModeSelect, setMode } from "./Permissions";
import { permissionsApi, type PermissionMode, type PermissionsApi } from "./permissionsApi";
import { Scripts } from "./Scripts";
import { Ship } from "./Ship";
import { attention, reason, statusLabel, type WorkspaceTab } from "./attention";
import { titleFromSlug } from "./shipApi";
import type { Agent, Workspace, WorkspacesApi } from "./workspaces";

// StatusChip shows a workspace's stage as a label with its own colour.
export function StatusChip({ ws }: { ws: Workspace }) {
  const a = attention(ws);
  return <span className={`chip chip-${a}`}>{statusLabel(ws)}</span>;
}

const tabs: { key: WorkspaceTab; label: string }[] = [
  { key: "agent", label: "Agent" },
  { key: "changes", label: "Changes" },
  { key: "pr", label: "Pull request" },
  { key: "activity", label: "Activity" },
  { key: "scripts", label: "Scripts" },
];

type Props = {
  ws: Workspace;
  repo: string;
  agents: Agent[];
  api: WorkspacesApi;
  refresh: () => Promise<void>;
  tab: WorkspaceTab;
  onTab: (tab: WorkspaceTab) => void;
  onHome: () => void;
  onSetUpAgents?: () => void;
  // confirm asks for a fresh passkey check when you have a passkey.
  confirm?: () => Promise<void>;
  permissions?: PermissionsApi;
};

// WorkspacePage shows one workspace: talk to its agent, review its changes,
// and open a pull request, each on its own tab.
export function WorkspacePage({ ws, repo, agents, api, refresh, tab, onTab, onHome, onSetUpAgents, confirm, permissions = defaultPermissions }: Props) {
  const [error, setError] = useState<string | null>(null);
  const [modeError, setModeError] = useState<string | null>(null);
  const [savingMode, setSavingMode] = useState(false);
  const running = ws.state === "running";
  const ready = ws.state !== "creating" && ws.state !== "failed" && ws.state !== "archived";
  const canResume =
    ws.state === "exited" &&
    ws.ended === "interrupted" &&
    // A chat agent picks up its last conversation whenever it starts.
    ((agents.find((a) => a.name === ws.agent)?.resume?.length ?? 0) > 0 || agents.some((a) => a.name === ws.agent && a.chat));

  async function act(action: () => Promise<unknown>, after?: () => void) {
    setError(null);
    try {
      await action();
      after?.();
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : String(err));
    }
    await refresh();
  }

  async function changeMode(mode: PermissionMode) {
    setSavingMode(true);
    setModeError(await setMode(() => permissions.setWorkspace(ws.id, mode), mode, confirm));
    setSavingMode(false);
    await refresh();
  }

  return (
    <div className="page workspace">
      <header className="page-head">
        <nav aria-label="Breadcrumb" className="crumbs">
          <button type="button" className="link" onClick={onHome}>
            Home
          </button>
          <span aria-hidden="true">/</span>
          <span>{repo}</span>
          <span aria-hidden="true">/</span>
          <span className="here">{ws.slug}</span>
          <StatusChip ws={ws} />
        </nav>
        <div className="actions">
          {canResume && (
            <button type="button" className="primary" onClick={() => void act(() => api.resume(ws.id))}>
              Resume
            </button>
          )}
          {running && (
            <button type="button" onClick={() => void act(() => api.stop(ws.id))}>
              Stop agent
            </button>
          )}
          {!running && ws.state !== "creating" && ws.state !== "archived" && (
            <button
              type="button"
              aria-label={`Archive ${ws.slug}`}
              onClick={() => void act(() => api.archive(ws.id), onHome)}
            >
              Archive
            </button>
          )}
        </div>
      </header>
      <div className="ws-title">
        <h1>{titleFromSlug(ws.slug)}</h1>
        <p className="muted">{reason(ws)}</p>
      </div>
      {error && <p role="alert">{error}</p>}

      {ready && (
        <>
          <div role="tablist" aria-label="Workspace views" className="tabs">
            {tabs.map((t) => (
              <button
                key={t.key}
                type="button"
                role="tab"
                id={`ws-tab-${t.key}`}
                aria-selected={tab === t.key}
                aria-controls="ws-panel"
                onClick={() => onTab(t.key)}
              >
                {t.label}
              </button>
            ))}
          </div>
          <div className="cols">
            <div role="tabpanel" id="ws-panel" aria-labelledby={`ws-tab-${tab}`} className="col-main">
              {tab === "agent" && (
                <AgentPanel
                  key={ws.id}
                  ws={ws}
                  agents={agents}
                  api={api}
                  onChange={refresh}
                  onSetUpAgents={onSetUpAgents}
                  confirm={confirm}
                />
              )}
              {tab === "changes" && (
                <>
                  <Changes key={ws.id} workspaceId={ws.id} />
                  {!running && (
                    <p className="hint">
                      Not quite right?{" "}
                      <button type="button" className="link" onClick={() => onTab("agent")}>
                        Ask the agent for changes
                      </button>
                    </p>
                  )}
                </>
              )}
              {tab === "pr" && <Ship key={ws.id} ws={ws} onChange={refresh} />}
              {tab === "activity" && <Activity key={ws.id} workspaceId={ws.id} running={running} onChange={refresh} />}
              {tab === "scripts" && <Scripts key={ws.id} ws={ws} repo={repo} onChange={refresh} confirm={confirm} />}
            </div>
            <aside className="rail" aria-label="Details">
              <section className="card">
                <h2>Details</h2>
                <dl className="kv">
                  <dt>Repository</dt>
                  <dd>{repo}</dd>
                  <dt>Branch</dt>
                  <dd>
                    <code>{ws.branch}</code>
                  </dd>
                  <dt>Agent</dt>
                  <dd>{ws.agent ?? "None yet"}</dd>
                  <dt>Folder</dt>
                  <dd>
                    <code>{ws.path}</code>
                  </dd>
                </dl>
              </section>
              <section className="card" aria-labelledby="ws-permissions">
                <h2 id="ws-permissions">Permissions</h2>
                <ModeSelect
                  label="Permission mode"
                  value={(ws.permissionMode ?? "supervised") as PermissionMode}
                  disabled={savingMode}
                  onChange={(m) => m && void changeMode(m)}
                />
                {running && !ws.chat && <span className="hint">A terminal agent follows a change from its next start.</span>}
                {modeError && <p role="alert">{modeError}</p>}
              </section>
              <section className="card soft">
                <h2>What happens next</h2>
                <ol className="steps-list">
                  <li>Give the agent a task, and answer it when it asks.</li>
                  <li>Check its work on the Changes tab.</li>
                  <li>Open a pull request from the Pull request tab.</li>
                </ol>
              </section>
            </aside>
          </div>
        </>
      )}
    </div>
  );
}

const defaultPermissions = permissionsApi();
