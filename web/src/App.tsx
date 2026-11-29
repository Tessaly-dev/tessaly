// SPDX-License-Identifier: Apache-2.0
import { useEffect, useState } from "react";
import { authApi, type AuthApi } from "./api";
import { fetchHealth, type Health } from "./health";
import { Repos } from "./Repos";
import { reposApi, type Repo, type ReposApi } from "./reposApi";
import { Home, needsYou, type HomeMode } from "./Home";
import { NewWorkspace } from "./NewWorkspace";
import { Settings, type Section } from "./Settings";
import { WorkspacePage } from "./WorkspacePage";
import type { WorkspaceTab } from "./attention";
import { recall, remember } from "./remember";
import { useWorkspaces } from "./useWorkspaces";
import { workspacesApi, type WorkspacesApi } from "./workspaces";
import { SignIn } from "./SignIn";
import { ResetNotice } from "./Passkeys";
import { signedOutEvent } from "./http";
import { passkeyApi, type LoginOptions, type PasskeyApi } from "./passkey";
import { UpdateNotice } from "./Updates";
import { updatesApi, type UpdateStatus, type UpdatesApi } from "./updatesApi";
import { agentsApi, type AgentsApi } from "./agentsApi";

type HealthState =
  | { kind: "loading" }
  | { kind: "ok"; health: Health }
  | { kind: "error"; message: string };

type AuthState = "checking" | "signedOut" | "signedIn";

type Props = {
  load?: () => Promise<Health>;
  auth?: AuthApi;
  // A token from the sign-in link, read once before the first render.
  initialToken?: string | null;
  repos?: ReposApi;
  workspaces?: WorkspacesApi;
  passkeys?: PasskeyApi;
  updates?: UpdatesApi;
  agents?: AgentsApi;
};

const defaultAuth = authApi();
const defaultRepos = reposApi();
const defaultWorkspaces = workspacesApi();
const defaultPasskeys = passkeyApi();
const defaultUpdates = updatesApi();
const defaultAgents = agentsApi();

export function App({ load = fetchHealth, auth = defaultAuth, initialToken = null, repos = defaultRepos,
  workspaces = defaultWorkspaces, passkeys = defaultPasskeys, updates = defaultUpdates, agents = defaultAgents,
}: Props) {
  const [health, setHealth] = useState<HealthState>({ kind: "loading" });
  const [authState, setAuthState] = useState<AuthState>("checking");
  const [loginOptions, setLoginOptions] = useState<LoginOptions | null>(null);

  useEffect(() => {
    let active = true;
    load()
      .then((h) => active && setHealth({ kind: "ok", health: h }))
      .catch((err: unknown) => active && setHealth({ kind: "error", message: errorText(err) }));
    return () => {
      active = false;
    };
  }, [load]);

  useEffect(() => {
    let active = true;
    // A link from "tess serve" carries the token. Sign in with it, then check
    // the session either way.
    (initialToken ? auth.signIn(initialToken).catch(() => undefined) : Promise.resolve())
      .then(() => auth.isSignedIn())
      .then((ok) => active && setAuthState(ok ? "signedIn" : "signedOut"))
      .catch(() => active && setAuthState("signedOut"));
    return () => {
      active = false;
    };
  }, [auth, initialToken]);

  // Any call that finds the session gone shows the sign-in form.
  useEffect(() => {
    const signedOut = () => setAuthState("signedOut");
    window.addEventListener(signedOutEvent, signedOut);
    return () => window.removeEventListener(signedOutEvent, signedOut);
  }, []);

  // The sign-in form needs to know which ways to sign in are open.
  useEffect(() => {
    if (authState !== "signedOut") return;
    let active = true;
    passkeys
      .loginOptions()
      .then((o) => active && setLoginOptions(o))
      .catch(() => active && setLoginOptions(null));
    return () => {
      active = false;
    };
  }, [authState, passkeys]);

  async function passkeySignIn() {
    await passkeys.signIn();
    setAuthState("signedIn");
  }

  async function signIn(token: string) {
    await auth.signIn(token);
    setAuthState("signedIn");
  }

  async function signOut() {
    await auth.signOut();
    setAuthState("signedOut");
  }

  const status =
    health.kind === "loading"
      ? "Checking the daemon..."
      : health.kind === "ok"
        ? `Daemon ${health.health.status}, version ${health.health.version}`
        : `Daemon unreachable: ${health.message}`;

  if (authState === "signedIn")
    return (
      <SignedIn
        repos={repos}
        workspaces={workspaces}
        passkeys={passkeys}
        updates={updates}
        agents={agents}
        connected={health.kind === "ok"}
        status={status}
        onSignOut={() => signOut().catch(() => undefined)}
      />
    );

  return (
    <main className="signed-out">
      <header className="top">
        <img src="/favicon.svg" alt="" width={32} height={32} />
        <h1>Tessaly</h1>
        <p role="status" className="hint">
          {status}
        </p>
      </header>
      {authState === "signedOut" && (
        <>
          <p>Run many coding agents in parallel, on your own machine.</p>
          <SignIn options={loginOptions} onSignIn={signIn} onPasskey={passkeySignIn} />
        </>
      )}
    </main>
  );
}

type Page = "home" | "workspace" | "new" | "repos" | "settings";

// isTyping reports whether a key press goes into a field, such as the
// terminal or a text box, where a shortcut must not fire.
function isTyping(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false;
  return target.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(target.tagName);
}

// SignedIn is the app: a menu at the side (at the bottom on a phone) and one
// page at a time. The repository list stays mounted, so other pages have it.
function SignedIn({ repos, workspaces, passkeys, updates, agents, connected, status, onSignOut }: {
  repos: ReposApi;
  workspaces: WorkspacesApi;
  passkeys: PasskeyApi;
  updates: UpdatesApi;
  agents: AgentsApi;
  connected: boolean;
  status: string;
  onSignOut: () => void;
}) {
  const [page, setPage] = useState<Page>("home");
  const [mode, setMode] = useState<HomeMode>(() => (recall("view") === "board" ? "board" : "list"));
  const [selected, setSelected] = useState<number | null>(null);
  const [wsTab, setWsTab] = useState<WorkspaceTab>("agent");
  const [section, setSection] = useState<Section>("agents");
  const [update, setUpdate] = useState<UpdateStatus | null>(null);
  const [repoList, setRepoList] = useState<Repo[]>([]);
  const work = useWorkspaces(workspaces);

  // The daemon checks for releases once a day. Asking it again every hour
  // picks up its answer in a tab that stays open. A failure shows nothing.
  useEffect(() => {
    let active = true;
    const load = () =>
      updates
        .status()
        .then((s) => active && setUpdate(s))
        .catch(() => undefined);
    void load();
    const timer = window.setInterval(load, 60 * 60 * 1000);
    return () => {
      active = false;
      window.clearInterval(timer);
    };
  }, [updates]);

  // N starts a new workspace, unless you are typing somewhere.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key.toLowerCase() !== "n" || e.ctrlKey || e.metaKey || e.altKey || isTyping(e.target)) return;
      e.preventDefault();
      setPage("new");
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  const open = (id: number, tab: WorkspaceTab) => {
    setSelected(id);
    setWsTab(tab);
    setPage("workspace");
  };
  const settings = (s: Section) => {
    setSection(s);
    setPage("settings");
  };
  const ws = work.list?.find((w) => w.id === selected && w.state !== "archived");
  const repoName = (id: number) => repoList.find((r) => r.id === id)?.name ?? `repo ${id}`;
  const count = needsYou(work.list ?? []);

  const nav: { key: Page; label: string; icon: string }[] = [
    { key: "home", label: "Home", icon: "M3 11l9-7 9 7v9a1 1 0 0 1-1 1h-5v-6h-6v6H4a1 1 0 0 1-1-1z" },
    { key: "repos", label: "Repositories", icon: "M3 6a1 1 0 0 1 1-1h5l2 2h9a1 1 0 0 1 1 1v10a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1z" },
    { key: "settings", label: "Settings", icon: "M4 6h9M19 6h1M4 12h3M13 12h7M4 18h11M20 18h0M16 3.5a2.5 2.5 0 1 1 0 5 2.5 2.5 0 0 1 0-5zM10 9.5a2.5 2.5 0 1 1 0 5 2.5 2.5 0 0 1 0-5zM17.5 15.5a2.5 2.5 0 1 1 0 5 2.5 2.5 0 0 1 0-5z" },
  ];
  // The workspace page belongs under Home in the menu.
  const current: Page = page === "workspace" ? "home" : page;

  return (
    <div className="shell">
      <aside className="side">
        <div className="brand">
          <img src="/favicon.svg" alt="" width={28} height={28} />
          <span>Tessaly</span>
        </div>
        <button type="button" className="primary new-btn" onClick={() => setPage("new")} aria-keyshortcuts="N">
          <Icon d="M12 5v14M5 12h14" />
          <span>New workspace</span>
          <kbd aria-hidden="true">N</kbd>
        </button>
        <nav aria-label="Main menu" className="menu">
          {nav.map((n) => (
            <button
              key={n.key}
              type="button"
              aria-current={current === n.key ? "page" : undefined}
              onClick={() => setPage(n.key)}
            >
              <Icon d={n.icon} />
              <span>{n.label}</span>
              {n.key === "home" && count > 0 && (
                <span className="badge-count" aria-label={`${count} need you`}>
                  {count}
                </span>
              )}
            </button>
          ))}
        </nav>
        <div className="side-foot">
          <p role="status" className={connected ? "conn ok" : "conn bad"}>
            {status}
          </p>
          <p>
            Connected to <code>{window.location.host}</code>
          </p>
          <button type="button" className="link" onClick={onSignOut}>
            Sign out
          </button>
        </div>
      </aside>

      <main className="content">
        <ResetNotice api={passkeys} />
        <UpdateNotice status={update} />
        {work.error && <p role="alert">{work.error}</p>}

        {page === "home" && (
          <Home
            list={work.list}
            repos={repoList}
            agents={work.agents}
            api={workspaces}
            refresh={work.refresh}
            mode={mode}
            onMode={(m) => {
              setMode(m);
              remember("view", m);
            }}
            onOpen={open}
            onNew={() => setPage("new")}
            onAddRepo={() => setPage("repos")}
            onSetUpAgents={() => settings("agents")}
          />
        )}
        {page === "workspace" &&
          (ws ? (
            <WorkspacePage
              ws={ws}
              repo={repoName(ws.repoId)}
              agents={work.agents}
              api={workspaces}
              refresh={work.refresh}
              tab={wsTab}
              onTab={setWsTab}
              onHome={() => setPage("home")}
              onSetUpAgents={() => settings("agents")}
            />
          ) : (
            <p className="hint">
              {work.list === null ? "Loading..." : "This workspace is gone or archived."}{" "}
              <button type="button" className="link" onClick={() => setPage("home")}>
                Back to Home
              </button>
            </p>
          ))}
        {page === "new" && (
          <NewWorkspace
            repos={repoList}
            agents={work.agents}
            api={workspaces}
            onCreated={(id) => {
              void work.refresh();
              open(id, "agent");
            }}
            onCancel={() => setPage("home")}
            onAddRepo={() => setPage("repos")}
            onSetUpAgents={() => settings("agents")}
          />
        )}
        <div hidden={page !== "repos"} className="page narrow">
          <Repos api={repos} onChange={setRepoList} />
        </div>
        {page === "settings" && (
          <Settings
            section={section}
            onSection={setSection}
            agents={agents}
            passkeys={passkeys}
            updates={updates}
            update={update}
            onUpdate={setUpdate}
            onAgentsChange={work.reloadAgents}
          />
        )}
      </main>
    </div>
  );
}

// Icon draws a small line icon. It is decoration: the text beside it names
// the action.
function Icon({ d }: { d: string }) {
  return (
    <svg className="icon" viewBox="0 0 24 24" aria-hidden="true" focusable="false">
      <path d={d} />
    </svg>
  );
}

function errorText(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}
