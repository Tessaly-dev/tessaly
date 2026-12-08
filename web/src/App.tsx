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
import { attention, statusLabel, type WorkspaceTab } from "./attention";
import { CommandBar, Shortcuts, type Command } from "./CommandBar";
import { titleFromSlug } from "./shipApi";
import { recall, remember } from "./remember";
import { useWorkspaces } from "./useWorkspaces";
import { workspacesApi, type WorkspacesApi } from "./workspaces";
import { SignIn } from "./SignIn";
import { ResetNotice } from "./Passkeys";
import { signedOutEvent } from "./http";
import { confirmFresh, passkeyApi, type LoginOptions, type PasskeyApi } from "./passkey";
import { UpdateNotice } from "./Updates";
import { updatesApi, type UpdateStatus, type UpdatesApi } from "./updatesApi";
import { agentsApi, type AgentsApi } from "./agentsApi";
import { pricesApi, type PricesApi } from "./pricesApi";
import { openTarget, pushApi, type PushApi } from "./pushApi";
import { issuesApi, type IssuesApi } from "./issuesApi";
import { CheckDot } from "./CheckDot";
import { readDraft, withoutDraft, type Draft } from "./promptLink";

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
  prices?: PricesApi;
  push?: PushApi;
  issues?: IssuesApi;
};

const defaultAuth = authApi();
const defaultRepos = reposApi();
const defaultWorkspaces = workspacesApi();
const defaultPasskeys = passkeyApi();
const defaultUpdates = updatesApi();
const defaultAgents = agentsApi();
const defaultPrices = pricesApi();
const defaultPush = pushApi();
const defaultIssues = issuesApi();

export function App({ load = fetchHealth, auth = defaultAuth, initialToken = null, repos = defaultRepos,
  workspaces = defaultWorkspaces, passkeys = defaultPasskeys, updates = defaultUpdates, agents = defaultAgents,
  prices = defaultPrices, push = defaultPush, issues = defaultIssues,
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
        prices={prices}
        push={push}
        issues={issues}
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
function SignedIn({ repos, workspaces, passkeys, updates, agents, prices, push, issues, connected, status, onSignOut }: {
  repos: ReposApi;
  workspaces: WorkspacesApi;
  passkeys: PasskeyApi;
  updates: UpdatesApi;
  agents: AgentsApi;
  prices: PricesApi;
  push: PushApi;
  issues: IssuesApi;
  connected: boolean;
  status: string;
  onSignOut: () => void;
}) {
  // A prompt link opens New workspace with its task filled in, and nothing
  // more: you still read it and press a button.
  const [draft, setDraft] = useState<Draft | null>(() => readDraft(window.location.search));
  const [page, setPage] = useState<Page>(draft ? "new" : "home");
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

  const [overlay, setOverlay] = useState<"commands" | "keys" | null>(null);

  // Keyboard shortcuts. Ctrl+K or Cmd+K opens the command bar anywhere but
  // the terminal, which needs Ctrl+K itself. The others fire only when you
  // are not typing: C or N for a new workspace, G then a letter to go to a
  // page, / for the command bar and ? for the list of shortcuts.
  useEffect(() => {
    let g = 0;
    const onKey = (e: KeyboardEvent) => {
      const key = e.key.toLowerCase();
      if (key === "k" && (e.ctrlKey || e.metaKey) && !e.altKey && !inTerminal(e.target)) {
        e.preventDefault();
        setOverlay((o) => (o === "commands" ? null : "commands"));
        return;
      }
      // Letters do nothing while a dialog is open, or while you type.
      if (e.ctrlKey || e.metaKey || e.altKey || isTyping(e.target) || document.querySelector("[aria-modal]")) return;
      const go = g > Date.now();
      g = 0;
      const to: Record<string, () => void> = go
        ? { h: () => home("list"), b: () => home("board"), r: () => setPage("repos"), s: () => setPage("settings") }
        : {
            c: () => setPage("new"),
            n: () => setPage("new"),
            "/": () => setOverlay("commands"),
            "?": () => setOverlay("keys"),
            g: () => (g = Date.now() + 1000),
          };
      if (!to[key]) return;
      e.preventDefault();
      to[key]();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  const open = (id: number, tab: WorkspaceTab) => {
    setSelected(id);
    setWsTab(tab);
    setPage("workspace");
  };

  // The address loses a prompt link's keys, so a reload does not draft the
  // task again, and leaving New workspace drops the draft.
  useEffect(() => {
    const { pathname, search, hash } = window.location;
    const clean = withoutDraft(pathname, search, hash);
    if (clean !== pathname + search + hash) window.history.replaceState(null, "", clean);
  }, []);
  useEffect(() => {
    if (page !== "new") setDraft(null);
  }, [page]);

  // A click on a notification opens its workspace: through the address when
  // it opens a new window, or a message from the service worker when a
  // Tessaly window is already open.
  useEffect(() => {
    const params = new URLSearchParams(window.location.search);
    const first = openTarget(params.get("workspace"));
    if (first !== null) {
      open(first, "agent");
      window.history.replaceState(null, "", "/");
    }
    const sw = "serviceWorker" in navigator ? navigator.serviceWorker : null;
    const onMessage = (e: MessageEvent) => {
      const data: unknown = e.data;
      if (typeof data !== "object" || data === null || (data as { type?: unknown }).type !== "tessaly:open") return;
      const id = openTarget((data as { workspace?: unknown }).workspace);
      if (id !== null) open(id, "agent");
    };
    sw?.addEventListener("message", onMessage);
    return () => sw?.removeEventListener("message", onMessage);
  }, []);
  function home(m: HomeMode) {
    setMode(m);
    remember("view", m);
    setPage("home");
  }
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
  const active = (work.list ?? []).filter((w) => w.state !== "archived");

  const commands: Command[] = [
    { id: "new", group: "Actions", label: "New workspace", keys: ["C"], run: () => setPage("new") },
    { id: "home", group: "Go to", label: "Home", keys: ["G", "H"], run: () => home("list") },
    { id: "board", group: "Go to", label: "Board", keys: ["G", "B"], run: () => home("board") },
    { id: "repos", group: "Go to", label: "Repositories", keys: ["G", "R"], run: () => setPage("repos") },
    { id: "s-agents", group: "Go to", label: "Settings: Agents", keys: ["G", "S"], run: () => settings("agents") },
    { id: "s-extensions", group: "Go to", label: "Settings: Extensions", run: () => settings("extensions") },
    { id: "s-notifications", group: "Go to", label: "Settings: Notifications", run: () => settings("notifications") },
    { id: "s-permissions", group: "Go to", label: "Settings: Permissions", run: () => settings("permissions") },
    { id: "s-prices", group: "Go to", label: "Settings: Model prices", run: () => settings("prices") },
    { id: "s-signin", group: "Go to", label: "Settings: Sign-in and passkeys", run: () => settings("signin") },
    { id: "s-updates", group: "Go to", label: "Settings: Updates", run: () => settings("updates") },
    ...active.map((w) => ({
      id: `ws-${w.id}`,
      group: "Workspaces",
      label: titleFromSlug(w.slug),
      hint: `${repoName(w.repoId)} · ${statusLabel(w)}`,
      run: () => open(w.id, "agent"),
    })),
    { id: "keys", group: "Help", label: "Keyboard shortcuts", keys: ["?"], run: () => setOverlay("keys") },
    { id: "signout", group: "Help", label: "Sign out", run: onSignOut },
  ];

  return (
    <div className="shell">
      <aside className="side">
        <div className="brand">
          <img src="/favicon.svg" alt="" width={22} height={22} />
          <span>Tessaly</span>
        </div>
        <button
          type="button"
          className="search-btn"
          onClick={() => setOverlay("commands")}
          aria-keyshortcuts="Control+K Meta+K"
        >
          <Icon d="M11 4a7 7 0 1 1 0 14 7 7 0 0 1 0-14zM20 20l-4-4" />
          <span>Search or jump to</span>
          <kbd aria-hidden="true">{isMac() ? "⌘K" : "Ctrl K"}</kbd>
        </button>
        <button type="button" className="new-btn" onClick={() => setPage("new")} aria-keyshortcuts="C N">
          <Icon d="M12 5v14M5 12h14" />
          <span>New workspace</span>
          <kbd aria-hidden="true">C</kbd>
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
        {active.length > 0 && (
          <nav aria-label="Workspaces" className="menu side-list">
            <h2>Workspaces</h2>
            {active.slice(0, 8).map((w) => (
              <button
                key={w.id}
                type="button"
                aria-current={page === "workspace" && selected === w.id ? "page" : undefined}
                onClick={() => open(w.id, "agent")}
              >
                <span className={`dot dot-${attention(w)}`} aria-hidden="true" />
                <span className="side-name">{w.slug}</span>
                <CheckDot ws={w} />
              </button>
            ))}
          </nav>
        )}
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
            onMode={home}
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
              confirm={() => confirmFresh(passkeys)}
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
            issues={issues}
            confirm={() => confirmFresh(passkeys)}
            draft={draft}
          />
        )}
        <div hidden={page !== "repos"}>
          <Repos api={repos} onChange={setRepoList} />
        </div>
        {page === "settings" && (
          <Settings
            section={section}
            onSection={setSection}
            agents={agents}
            issues={issues}
            prices={prices}
            passkeys={passkeys}
            push={push}
            updates={updates}
            update={update}
            onUpdate={setUpdate}
            onAgentsChange={work.reloadAgents}
          />
        )}
      </main>
      {overlay === "commands" && <CommandBar commands={commands} onClose={() => setOverlay(null)} />}
      {overlay === "keys" && <Shortcuts onClose={() => setOverlay(null)} />}
    </div>
  );
}

function isMac(): boolean {
  return /Mac|iPhone|iPad/.test(navigator.platform);
}

// inTerminal reports whether a key press goes to an agent's terminal.
function inTerminal(target: EventTarget | null): boolean {
  return target instanceof HTMLElement && target.closest(".terminal") !== null;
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
