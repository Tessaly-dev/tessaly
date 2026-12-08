// SPDX-License-Identifier: Apache-2.0
import { useEffect, useRef, useState, type FormEvent } from "react";
import { IssuePicker } from "./IssuePicker";
import { ModeSelect } from "./Permissions";
import { modeLabel, permissionsApi, type PermissionMode, type PermissionsApi } from "./permissionsApi";
import { issuesApi, type IssueDetail, type IssuesApi } from "./issuesApi";
import { SearchPicker } from "./SearchPicker";
import { listBranches, listPulls, type Branches, type ListBranches, type ListPulls, type Pull, type Repo } from "./reposApi";
import type { Draft } from "./promptLink";
import { pick, remember } from "./remember";
import { nameFromTask, slugify, type Agent, type WorkspacesApi } from "./workspaces";

type Props = {
  repos: Repo[];
  agents: Agent[];
  api: WorkspacesApi;
  // onCreated opens the new workspace.
  onCreated: (id: number) => void;
  onCancel: () => void;
  onAddRepo: () => void;
  onSetUpAgents: () => void;
  issues?: IssuesApi;
  branches?: ListBranches;
  pulls?: ListPulls;
  permissions?: PermissionsApi;
  // confirm asks for a fresh passkey check when you have a passkey.
  confirm?: () => Promise<void>;
  // draft fills in the form from a prompt link. It never creates or starts
  // anything on its own.
  draft?: Draft | null;
};

// NewWorkspace creates a workspace from a task, and starts its agent on it.
// The name and branch come from the task, and can be changed under More
// options. The repository and agent default to the ones used last, or to
// the ones a prompt link names when you have them.
export function NewWorkspace({ repos, agents, api, onCreated, onCancel, onAddRepo, onSetUpAgents, issues = defaultIssues, branches = defaultBranches, pulls = defaultPulls, permissions = defaultPermissions, confirm, draft = null }: Props) {
  const [task, setTask] = useState(draft?.task ?? "");
  const [repoName, setRepoName] = useState(draft?.repo ?? "");
  const [agentName, setAgentName] = useState(draft?.agent ?? "");
  // The link's base branch waits for the branch list, and only counts once.
  const draftBase = useRef(draft?.base ?? "");
  const [baseMissing, setBaseMissing] = useState(false);
  const [name, setName] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [picking, setPicking] = useState(false);
  const [issue, setIssue] = useState<IssueDetail | null>(null);
  const [linear, setLinear] = useState(false);
  const [base, setBase] = useState("");
  const [branchList, setBranchList] = useState<Branches | null>(null);
  const [pull, setPull] = useState<Pull | null>(null);
  const [pickingPull, setPickingPull] = useState(false);
  const [mode, setMode] = useState<PermissionMode | "">("");
  const [defaultMode, setDefaultMode] = useState<PermissionMode | null>(null);

  useEffect(() => {
    permissions.getDefault().then(setDefaultMode, () => setDefaultMode(null));
  }, [permissions]);

  // Offer Linear only when its extension is on and has a key.
  useEffect(() => {
    issues.linear().then(
      (s) => setLinear(s.enabled && s.hasKey),
      () => setLinear(false),
    );
  }, [issues]);

  const repo = repos.find((r) => r.name === repoName) ?? pick(repos, "repo");
  const agent = agents.find((a) => a.name === agentName) ?? pick(agents, "agent");
  const slug = slugify(name ?? nameFromTask(task));
  const repoId = repo?.id;

  // Load the repository's branches for the base branch choice. A new
  // repository starts again from its current branch.
  useEffect(() => {
    setBase("");
    setPull(null);
    setPickingPull(false);
    setBranchList(null);
    if (repoId === undefined) return;
    let live = true;
    branches(repoId).then(
      (b) => {
        if (!live) return;
        setBranchList(b);
        const want = draftBase.current;
        draftBase.current = "";
        if (!want) return;
        if (b.branches.some((x) => x.name === want)) setBase(want);
        else setBaseMissing(true);
      },
      () => {
        if (!live) return;
        setBranchList(null);
        if (draftBase.current) setBaseMissing(true);
        draftBase.current = "";
      },
    );
    return () => {
      live = false;
    };
  }, [branches, repoId]);

  // pickIssue fills in the task from an issue and names the workspace after
  // it, such as "12-fix-login".
  function pickIssue(is: IssueDetail) {
    setIssue(is);
    setTask(is.prompt);
    setName(slugify(`${is.ref} ${is.title.split(/\s+/).slice(0, 4).join(" ")}`));
    setPicking(false);
  }

  function clearIssue() {
    setIssue(null);
    setTask("");
    setName(null);
  }

  // pickPull starts the workspace from a pull request's branch, and names
  // it after the pull request when you have not named it yourself.
  function pickPull(p: Pull) {
    setPull(p);
    setPickingPull(false);
    if (name === null) setName(pullName(p));
  }

  // clearPull goes back to a base branch, and drops a name taken from the
  // pull request.
  function clearPull() {
    if (pull && name === pullName(pull)) setName(null);
    setPull(null);
  }

  async function create(start: boolean) {
    if (!repo) return;
    if (!slug) {
      setError("Describe the task, or give the workspace a name under More options.");
      return;
    }
    setBusy(true);
    setError(null);
    try {
      // Full access needs a fresh passkey, unless it is your default.
      if (mode === "full" && defaultMode !== "full") await confirm?.();
      const from = pull ? { pr: pull.number } : base ? { base } : undefined;
      const ws = await api.create(repo.id, slug, mode ? { ...from, permissionMode: mode } : from);
      remember("repo", repo.name);
      if (start && agent) {
        remember("agent", agent.name);
        await api.start(ws.id, agent.name, task);
      }
      onCreated(ws.id);
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : String(err));
    }
    setBusy(false);
  }

  function submit(e: FormEvent) {
    e.preventDefault();
    void create(true);
  }

  return (
    <div className="page narrow">
      <header className="page-head">
        <div className="page-title">
          <h1>New workspace</h1>
          <p className="muted">Each workspace is its own branch and folder, so agents never get in each other's way.</p>
        </div>
      </header>

      {draft && (
        <DraftNotice
          draft={draft}
          repoMissing={!!draft.repo && repos.length > 0 && !repos.some((r) => r.name === draft.repo)}
          agentMissing={!!draft.agent && agents.length > 0 && !agents.some((a) => a.name === draft.agent)}
          baseMissing={baseMissing}
        />
      )}

      {repos.length === 0 ? (
        <section className="card pad">
          <p>Add a repository first. Agents work on copies of it.</p>
          <button type="button" className="primary" onClick={onAddRepo}>
            Add a repository
          </button>
        </section>
      ) : (
        <form className="card steps" onSubmit={submit} aria-label="New workspace">
          <div className="step">
            <span className="num" aria-hidden="true">
              1
            </span>
            <div className="step-body">
              <label htmlFor="new-task" className="step-label">
                What should the agent do?
              </label>
              <span className="hint" id="new-task-hint">
                This is the agent's first prompt. You can talk to it more once it starts.
              </span>
              {issue ? (
                <p className="issue-chip">
                  From issue{" "}
                  <a href={issue.url} target="_blank" rel="noreferrer noopener">
                    {issue.label}
                  </a>{" "}
                  {issue.title}{" "}
                  <button type="button" className="link" onClick={clearIssue}>
                    Clear
                  </button>
                </p>
              ) : (
                !picking &&
                repo && (
                  <button type="button" className="link start-issue" onClick={() => setPicking(true)}>
                    Start from an issue
                  </button>
                )
              )}
              {picking && repo && <IssuePicker repoId={repo.id} linear={linear} api={issues} onPick={pickIssue} onClose={() => setPicking(false)} />}
              <textarea
                id="new-task"
                aria-describedby="new-task-hint"
                value={task}
                onChange={(e) => setTask(e.target.value)}
                rows={4}
                placeholder="Fix the login redirect loop after a session expires. Add a test for it."
              />
            </div>
          </div>
          <div className="step">
            <span className="num" aria-hidden="true">
              2
            </span>
            <label className="step-body">
              <span className="step-label">Repository</span>
              <select
                value={repo?.name}
                onChange={(e) => {
                  setRepoName(e.target.value);
                  setPicking(false);
                }}
              >
                {repos.map((r) => (
                  <option key={r.id} value={r.name}>
                    {r.name}
                  </option>
                ))}
              </select>
            </label>
          </div>
          <div className="step">
            <span className="num" aria-hidden="true">
              3
            </span>
            <fieldset className="step-body">
              <legend className="step-label">Agent</legend>
              {agents.length === 0 ? (
                <p className="hint">
                  No agents set up yet.{" "}
                  <button type="button" className="link" onClick={onSetUpAgents}>
                    Set up an agent
                  </button>
                </p>
              ) : (
                <div className="choices">
                  {agents.map((a) => (
                    <label key={a.name} className={a.name === agent?.name ? "choice on" : "choice"}>
                      <input
                        type="radio"
                        name="agent"
                        value={a.name}
                        checked={a.name === agent?.name}
                        onChange={() => setAgentName(a.name)}
                      />
                      {a.name}
                    </label>
                  ))}
                </div>
              )}
            </fieldset>
          </div>
          <details className="more">
            <summary>
              More options{" "}
              <span className="muted">
                branch <code>tess/{slug || "..."}</code>
                {(pull || base) && (
                  <>
                    {" "}
                    from <code>{pull ? `#${pull.number}` : base}</code>
                  </>
                )}
                {mode && <>, {modeLabel(mode).toLowerCase()}</>}
              </span>
            </summary>
            <label>
              Workspace name
              <input
                value={name ?? nameFromTask(task)}
                onChange={(e) => setName(e.target.value)}
                placeholder="fix-login"
                maxLength={48}
              />
            </label>
            {pull ? (
              <div className="pull-chip">
                <p className="issue-chip">
                  From pull request{" "}
                  <a href={pull.url} target="_blank" rel="noreferrer noopener">
                    #{pull.number}
                  </a>{" "}
                  {pull.title}{" "}
                  <button type="button" className="link" onClick={clearPull}>
                    Clear
                  </button>
                </p>
                <span className="hint">
                  {pull.fork
                    ? "This pull request comes from a fork, so someone outside the repository wrote its code. Review it before an agent or script runs it: setup does not run on its own here. Ship opens a new pull request with your changes."
                    : <>Ship pushes to its branch <code>{pull.headBranch}</code>, so the same pull request updates.</>}
                </span>
              </div>
            ) : (
              <>
                <label>
                  Base branch
                  <select value={base} onChange={(e) => setBase(e.target.value)} aria-describedby="new-base-hint">
                    <option value="">{branchList?.current ? `Current branch (${branchList.current})` : "Current commit (HEAD)"}</option>
                    {branchList?.branches.map((b) => (
                      <option key={(b.remote ? "r:" : "l:") + b.name} value={b.name}>
                        {b.name}
                      </option>
                    ))}
                  </select>
                </label>
                <span className="hint" id="new-base-hint">
                  The workspace starts from this branch, and its pull request goes into it. Fetch first to see new remote branches.
                </span>
                {!pickingPull && repo && (
                  <button type="button" className="link start-issue" onClick={() => setPickingPull(true)}>
                    Start from a pull request
                  </button>
                )}
                {pickingPull && repo && (
                  <SearchPicker<Pull>
                    label="Open pull requests"
                    what="pull requests"
                    placeholder="Search pull requests"
                    load={(q) => pulls(repo.id, q)}
                    reloadKey={String(repo.id)}
                    row={(p) => ({ key: String(p.number), label: `#${p.number}`, title: p.title })}
                    onPick={pickPull}
                    onClose={() => setPickingPull(false)}
                  />
                )}
              </>
            )}
            <ModeSelect label="Permissions" value={mode} onChange={setMode} empty={`Default (${modeLabel(defaultMode ?? "supervised")})`} />
          </details>
          {error && (
            <p role="alert" className="pad-x">
              {error}
            </p>
          )}
          <div className="form-actions">
            <button type="button" className="ghost" onClick={onCancel}>
              Cancel
            </button>
            <button type="button" disabled={busy} onClick={() => void create(false)}>
              Create without starting
            </button>
            <button type="submit" className="primary" disabled={busy || !agent || !task.trim()}>
              Create and start agent
            </button>
          </div>
        </form>
      )}
    </div>
  );
}

// DraftNotice says the task came from a link, so you read it before you
// start an agent on it, and names anything the link asked for that you do
// not have. The names show as plain text.
function DraftNotice({ draft, repoMissing, agentMissing, baseMissing }: { draft: Draft; repoMissing: boolean; agentMissing: boolean; baseMissing: boolean }) {
  const missing = [
    repoMissing && `repository ${draft.repo}`,
    agentMissing && `agent ${draft.agent}`,
    baseMissing && `branch ${draft.base}`,
  ].filter((m): m is string => !!m);
  return (
    <div role="note" className="notice draft-notice">
      <p>
        <strong>This task came from a link.</strong> Read it before you start an agent on it. Nothing runs until you press a button.
        {missing.length > 0 && <> The link asked for {missing.join(", ")}, which you do not have, so the form uses your usual choice.</>}
      </p>
    </div>
  );
}

// pullName names a workspace after a pull request, such as "pr-3-fix-login".
function pullName(p: Pull) {
  return slugify(`pr ${p.number} ${p.title.split(/\s+/).slice(0, 4).join(" ")}`);
}

const defaultIssues = issuesApi();
const defaultBranches = listBranches();
const defaultPulls = listPulls();
const defaultPermissions = permissionsApi();
