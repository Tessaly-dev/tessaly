// SPDX-License-Identifier: Apache-2.0
import { useEffect, useState } from "react";
import { authApi, type AuthApi } from "./api";
import { fetchHealth, type Health } from "./health";
import { Repos } from "./Repos";
import { reposApi, type Repo, type ReposApi } from "./reposApi";
import { Board } from "./Board";
import { Home } from "./Home";
import { useWorkspaces } from "./useWorkspaces";
import { workspacesApi, type WorkspacesApi } from "./workspaces";
import { SignIn } from "./SignIn";
import { Passkeys, ResetNotice } from "./Passkeys";
import { signedOutEvent } from "./http";
import { passkeyApi, type LoginOptions, type PasskeyApi } from "./passkey";
import { UpdateNotice, UpdateSettings } from "./Updates";
import { updatesApi, type UpdateStatus, type UpdatesApi } from "./updatesApi";
import { AgentSettings } from "./AgentSettings";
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

  return (
    <main>
      <header className="top">
        <img src="/favicon.svg" alt="" width={32} height={32} />
        <h1>Tessaly</h1>
        <p role="status" className="hint">
          {health.kind === "loading" && "Checking the daemon..."}
          {health.kind === "ok" && `Daemon ${health.health.status}, version ${health.health.version}`}
          {health.kind === "error" && `Daemon unreachable: ${health.message}`}
        </p>
        {authState === "signedIn" && (
          <button type="button" onClick={() => signOut().catch(() => undefined)}>
            Sign out
          </button>
        )}
      </header>
      {authState === "signedOut" && (
        <>
          <p>Run many coding agents in parallel, on your own machine.</p>
          <SignIn options={loginOptions} onSignIn={signIn} onPasskey={passkeySignIn} />
        </>
      )}
      {authState === "signedIn" && (
        <SignedIn repos={repos} workspaces={workspaces} passkeys={passkeys} updates={updates} agents={agents} />
      )}
    </main>
  );
}

type Tab = "home" | "board" | "repos" | "passkeys" | "settings";

const tabs: { key: Tab; label: string }[] = [
  { key: "home", label: "Home" },
  { key: "board", label: "Board" },
  { key: "repos", label: "Repositories" },
  { key: "passkeys", label: "Passkeys" },
  { key: "settings", label: "Settings" },
];

// SignedIn holds the tabs. Every panel stays mounted, so a terminal keeps
// its connection and the repo list stays loaded while another tab shows.
function SignedIn({ repos, workspaces, passkeys, updates, agents }: {
  repos: ReposApi;
  workspaces: WorkspacesApi;
  passkeys: PasskeyApi;
  updates: UpdatesApi;
  agents: AgentsApi;
}) {
  const [tab, setTab] = useState<Tab>("home");
  const [update, setUpdate] = useState<UpdateStatus | null>(null);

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
  const [repoList, setRepoList] = useState<Repo[]>([]);
  const [selected, setSelected] = useState<number | null>(null);
  const work = useWorkspaces(workspaces);

  return (
    <>
      <ResetNotice api={passkeys} />
      <UpdateNotice status={update} />
      <nav role="tablist" aria-label="Views" className="tabs">
        {tabs.map((t) => (
          <button
            key={t.key}
            type="button"
            role="tab"
            id={`tab-${t.key}`}
            aria-selected={tab === t.key}
            aria-controls={`panel-${t.key}`}
            onClick={() => setTab(t.key)}
          >
            {t.label}
          </button>
        ))}
      </nav>
      {work.error && <p role="alert">{work.error}</p>}
      <div role="tabpanel" id="panel-home" aria-labelledby="tab-home" hidden={tab !== "home"}>
        <Home
          list={work.list}
          repos={repoList}
          agents={work.agents}
          api={workspaces}
          refresh={work.refresh}
          selected={selected}
          onSelect={setSelected}
          onSetUpAgents={() => setTab("settings")}
        />
      </div>
      <div role="tabpanel" id="panel-board" aria-labelledby="tab-board" hidden={tab !== "board"}>
        <Board
          list={work.list}
          repos={repoList}
          onOpen={(id) => {
            setSelected(id);
            setTab("home");
          }}
        />
      </div>
      <div role="tabpanel" id="panel-repos" aria-labelledby="tab-repos" hidden={tab !== "repos"}>
        <Repos api={repos} onChange={setRepoList} />
      </div>
      <div role="tabpanel" id="panel-passkeys" aria-labelledby="tab-passkeys" hidden={tab !== "passkeys"}>
        {tab === "passkeys" && <Passkeys api={passkeys} />}
      </div>
      <div role="tabpanel" id="panel-settings" aria-labelledby="tab-settings" hidden={tab !== "settings"}>
        {tab === "settings" && <AgentSettings api={agents} passkeys={passkeys} onChange={work.reloadAgents} />}
        <UpdateSettings api={updates} status={update} onChange={setUpdate} />
      </div>
    </>
  );
}

function errorText(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}
