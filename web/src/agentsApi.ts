// SPDX-License-Identifier: Apache-2.0
import { apiFetch, errorFrom } from "./http";
import type { Agent } from "./workspaces";

// Preset is an agent CLI Tessaly knows. path is where tess serve found it,
// or "" when it is not installed. chat is true for one that speaks ACP, and
// install is the command that installs it, for you to run.
export type Preset = {
  name: string;
  label: string;
  command: string[];
  resume?: string[];
  chat?: boolean;
  install?: string;
  path: string;
};

export type AgentInput = { name: string; command: string[]; resume: string[]; chat: boolean };

export type AgentsApi = {
  list(): Promise<Agent[]>;
  presets(): Promise<Preset[]>;
  add(a: AgentInput): Promise<Agent>;
  update(a: AgentInput): Promise<Agent>;
  remove(name: string): Promise<void>;
};

export function agentsApi(fetcher: typeof fetch = apiFetch): AgentsApi {
  async function send(method: string, path: string, action: string, body?: unknown): Promise<Response> {
    const res = await fetcher(path, {
      method,
      headers: body === undefined ? {} : { "Content-Type": "application/json" },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
    if (!res.ok) throw await errorFrom(res, action);
    return res;
  }
  const path = (name: string) => `/api/v1/agents/${encodeURIComponent(name)}`;

  return {
    async list() {
      return (await (await send("GET", "/api/v1/agents", "listing agents")).json()) as Agent[];
    },
    async presets() {
      return (await (await send("GET", "/api/v1/agents/presets", "finding agent CLIs")).json()) as Preset[];
    },
    async add(a) {
      return (await (await send("POST", "/api/v1/agents", "adding the agent", a)).json()) as Agent;
    },
    async update(a) {
      const body = { command: a.command, resume: a.resume, chat: a.chat };
      return (await (await send("PUT", path(a.name), "saving the agent", body)).json()) as Agent;
    },
    async remove(name) {
      await send("DELETE", path(name), "removing the agent");
    },
  };
}

// toLines shows an argv as one argument per line, which is how the form
// edits it. No quoting is needed, because Tessaly never uses a shell.
export function toLines(argv: string[] | undefined): string {
  return (argv ?? []).join("\n");
}

// fromLines reads one argument per line. It drops blank lines and the
// spaces around each line, since an argument rarely starts or ends with one.
export function fromLines(text: string): string[] {
  return text
    .split("\n")
    .map((l) => l.trim())
    .filter((l) => l !== "");
}
