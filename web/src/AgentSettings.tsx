// SPDX-License-Identifier: Apache-2.0
import { useCallback, useEffect, useState, type FormEvent } from "react";
import { fromLines, toLines, type AgentsApi, type Preset } from "./agentsApi";
import type { PasskeyApi } from "./passkey";
import type { Agent } from "./workspaces";

type Props = {
  api: AgentsApi;
  passkeys: PasskeyApi;
  // onChange runs after any change, so other tabs reload the agent list.
  onChange: () => void;
};

const empty = { editing: null as string | null, name: "", command: "", resume: "", chat: false };

// AgentSettings lists the agents, offers the agent CLIs installed on this
// machine in one click, and adds, changes and removes agents. Changes apply
// at once. Each change runs a command on this machine later, so it asks for
// a passkey first when you have one.
export function AgentSettings({ api, passkeys, onChange }: Props) {
  const [agents, setAgents] = useState<Agent[] | null>(null);
  const [presets, setPresets] = useState<Preset[]>([]);
  const [form, setForm] = useState(empty);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const load = useCallback(async () => {
    try {
      setAgents(await api.list());
    } catch (err: unknown) {
      setError(errorText(err));
    }
  }, [api]);

  useEffect(() => {
    void load();
    api
      .presets()
      .then(setPresets)
      .catch(() => setPresets([]));
  }, [api, load]);

  // confirmPasskey asks for a passkey when you have one and have not used
  // it in the last few minutes. Without passkeys there is nothing to ask.
  async function confirmPasskey() {
    let current;
    try {
      current = await passkeys.list();
    } catch {
      return; // Passkeys are off. The daemon still has the last word.
    }
    if (current.passkeys.length > 0 && !current.fresh) await passkeys.verify();
  }

  async function run(action: () => Promise<unknown>): Promise<boolean> {
    setBusy(true);
    setError(null);
    try {
      await confirmPasskey();
      await action();
      return true;
    } catch (err: unknown) {
      setError(errorText(err));
      return false;
    } finally {
      setBusy(false);
      await load();
      onChange();
    }
  }

  async function save(e: FormEvent) {
    e.preventDefault();
    const input = {
      name: form.name.trim(),
      command: fromLines(form.command),
      resume: form.chat ? [] : fromLines(form.resume),
      chat: form.chat,
    };
    const ok = await run(() => (form.editing ? api.update(input) : api.add(input)));
    if (ok) setForm(empty);
  }

  const names = new Set((agents ?? []).map((a) => a.name));
  const found = presets.filter((p) => p.path !== "" && !names.has(p.name));
  // Chat presets that need a program you have not installed yet.
  const missing = presets.filter((p) => p.path === "" && p.chat && p.install && !names.has(p.name));

  return (
    <section aria-labelledby="agents-title">
      <h2 id="agents-title">Agents</h2>
      <p className="hint">
        An agent is a coding CLI that Tessaly runs in a workspace. Changes apply at once. Because Tessaly runs the
        command on this machine, adding or changing an agent asks for your passkey when you have one.
      </p>
      {agents === null && !error && <p>Loading...</p>}
      {agents?.length === 0 && <p>No agents yet.</p>}
      {agents && agents.length > 0 && (
        <ul className="repos" aria-label="Agents">
          {agents.map((a) => (
            <li key={a.name}>
              <strong>{a.name}</strong> <code>{a.command.join(" ")}</code>{" "}
              {a.chat && <span className="chip chip-idle">Chat</span>}{" "}
              {a.source === "config" ? (
                <span className="hint">Set in config.toml</span>
              ) : (
                <>
                  <button
                    type="button"
                    disabled={busy}
                    aria-label={`Edit ${a.name}`}
                    onClick={() =>
                      setForm({
                        editing: a.name,
                        name: a.name,
                        command: toLines(a.command),
                        resume: toLines(a.resume),
                        chat: a.chat ?? false,
                      })
                    }
                  >
                    Edit
                  </button>{" "}
                  <button
                    type="button"
                    disabled={busy}
                    aria-label={`Remove ${a.name}`}
                    onClick={() => void run(() => api.remove(a.name))}
                  >
                    Remove
                  </button>
                </>
              )}
            </li>
          ))}
        </ul>
      )}

      {found.length > 0 && (
        <>
          <h3>Found on this machine</h3>
          <ul className="repos" aria-label="Agent CLIs found on this machine">
            {found.map((p) => (
              <li key={p.name}>
                <button
                  type="button"
                  disabled={busy}
                  onClick={() =>
                    void run(() =>
                      api.add({ name: p.name, command: p.command, resume: p.resume ?? [], chat: p.chat ?? false }),
                    )
                  }
                >
                  Add {p.label}
                </button>{" "}
                <span className="hint">
                  {p.path}, runs <code>{p.command.join(" ")}</code>
                  {p.chat ? " as a chat" : ""}
                </span>
              </li>
            ))}
          </ul>
        </>
      )}

      {missing.length > 0 && (
        <>
          <h3>Chat with more agents</h3>
          <p className="hint">These agents show as a chat once you install a small program. Run the command, then reload.</p>
          <ul className="repos" aria-label="Adapters to install">
            {missing.map((p) => (
              <li key={p.name}>
                {p.label}: <code>{p.install}</code>
              </li>
            ))}
          </ul>
        </>
      )}

      <h3>{form.editing ? `Change ${form.editing}` : "Add an agent"}</h3>
      <form onSubmit={(e) => void save(e)} className="agent-form">
        <label>
          Name
          <input
            value={form.name}
            onChange={(e) => setForm({ ...form, name: e.target.value })}
            disabled={form.editing !== null}
            placeholder="claude"
            maxLength={32}
            required
          />
        </label>
        <label>
          Command, one argument per line
          <textarea
            value={form.command}
            onChange={(e) => setForm({ ...form, command: e.target.value })}
            rows={3}
            placeholder={"claude\n{prompt}"}
            required
          />
        </label>
        <label className="inline">
          <input type="checkbox" checked={form.chat} onChange={(e) => setForm({ ...form, chat: e.target.checked })} />
          Speaks ACP, so show it as a chat
        </label>
        {!form.chat && (
          <label>
            Resume command, optional
            <textarea
              value={form.resume}
              onChange={(e) => setForm({ ...form, resume: e.target.value })}
              rows={2}
              placeholder={"claude\n--continue"}
            />
          </label>
        )}
        {form.chat ? (
          <p className="hint">
            Tessaly sends your task as the first chat message, and the agent picks up its last conversation when it
            starts again, so the command needs no <code>{"{prompt}"}</code> and no resume command.
          </p>
        ) : (
          <p className="hint">
            A line that is exactly <code>{"{prompt}"}</code> becomes your prompt, and <code>{"{prompt_file}"}</code>{" "}
            becomes the path of a file that holds it. Tessaly never uses a shell, so <code>|</code>, <code>&&</code>{" "}
            and <code>$VAR</code> mean nothing special.
          </p>
        )}
        <button type="submit" className="primary" disabled={busy}>
          {form.editing ? "Save changes" : "Add agent"}
        </button>{" "}
        {form.editing && (
          <button type="button" onClick={() => setForm(empty)}>
            Cancel
          </button>
        )}
      </form>
      {error && <p role="alert">{error}</p>}
    </section>
  );
}

function errorText(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}
