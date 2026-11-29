// SPDX-License-Identifier: Apache-2.0

type Props = {
  hasAgents: boolean;
  hasRepos: boolean;
  onSetUpAgents: () => void;
  onAddRepo: () => void;
  onNew: () => void;
};

// FirstRun shows the three steps to a first running agent, while there is no
// workspace yet.
export function FirstRun({ hasAgents, hasRepos, onSetUpAgents, onAddRepo, onNew }: Props) {
  const steps = [
    {
      title: "Add an agent",
      text: "An agent is a coding CLI, such as claude or codex, that Tessaly runs for you.",
      done: hasAgents,
      action: "Set up agents",
      onClick: onSetUpAgents,
    },
    {
      title: "Add a repository",
      text: "Pick a git repository on this machine. Agents work on copies of it, never on your checkout.",
      done: hasRepos,
      action: "Add a repository",
      onClick: onAddRepo,
    },
    {
      title: "Start your first workspace",
      text: "Tell the agent what to do. It works on its own branch while you do something else.",
      done: false,
      action: "New workspace",
      onClick: onNew,
    },
  ];
  const current = steps.findIndex((s) => !s.done);
  const doneCount = steps.filter((s) => s.done).length;

  return (
    <div className="page narrow">
      <header className="page-head">
        <div className="page-title">
          <h1>Welcome to Tessaly</h1>
          <p className="muted">Three steps, then your first agent is at work.</p>
        </div>
      </header>
      <section className="card setup" aria-labelledby="setup-title">
        <div className="setup-head">
          <h2 id="setup-title">Get set up</h2>
          <span className="muted">
            {doneCount} of {steps.length} done
          </span>
        </div>
        <ol>
          {steps.map((s, i) => (
            <li key={s.title} className={i === current ? "current" : undefined} aria-current={i === current ? "step" : undefined}>
              <span className={`badge${s.done ? " done" : ""}`} aria-hidden="true">
                {s.done ? "✓" : i + 1}
              </span>
              <div className="setup-body">
                <strong>
                  {s.title}
                  {s.done && <span className="sr-only"> (done)</span>}
                </strong>
                <span className="muted">{s.text}</span>
              </div>
              <button
                type="button"
                className={i === current ? "primary" : undefined}
                onClick={s.onClick}
                disabled={i > current && current !== -1}
              >
                {s.action}
              </button>
            </li>
          ))}
        </ol>
      </section>
      <section aria-labelledby="how-title" className="how">
        <h2 id="how-title">How it works</h2>
        <div className="how-grid">
          <div>
            <strong>1. You give a task</strong>
            <span>Each task gets a workspace: its own git branch and folder.</span>
          </div>
          <div>
            <strong>2. The agent works</strong>
            <span>Watch it live. When it asks you something, Home shows it under Waiting for your reply.</span>
          </div>
          <div>
            <strong>3. You review and ship</strong>
            <span>Check the changes, ask for fixes, then open a pull request.</span>
          </div>
        </div>
      </section>
    </div>
  );
}
