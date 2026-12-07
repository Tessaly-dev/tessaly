// SPDX-License-Identifier: Apache-2.0
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { Scripts } from "./Scripts";
import type { ScriptsApi, ScriptsView } from "./scriptsApi";
import type { Workspace } from "./workspaces";

vi.mock("./Terminal", () => ({ Terminal: () => null }));

afterEach(cleanup);

const ws: Workspace = { id: 4, repoId: 2, slug: "w", branch: "tess/w", base: "", path: "", state: "ready", createdAt: "" };
const none: ScriptsView = { exists: false, scripts: { setup: "", dev: "", test: "", cleanup: "" }, content: "", hash: "", trusted: false };
const file: ScriptsView = {
  exists: true,
  scripts: { setup: "pnpm install", dev: "", test: "pnpm test", cleanup: "" },
  content: 'setup = "pnpm install"\ntest = "pnpm test"\n',
  hash: "h1",
  trusted: false,
};

function fakeApi(view: ScriptsView): ScriptsApi {
  return {
    get: vi.fn(async () => view),
    save: vi.fn(async (_id, scripts) => ({ ...file, scripts, trusted: true })),
    trust: vi.fn(async () => ({ ...view, trusted: true })),
    run: vi.fn(async (_id, name) => ({ name, running: true })),
    stop: vi.fn(async () => ({ name: "test" as const, running: false, exitCode: -1 })),
  };
}

const noop = async () => undefined;

describe("Scripts", () => {
  it("adds scripts from the UI after a passkey check", async () => {
    const api = fakeApi(none);
    const confirm = vi.fn(noop);
    render(<Scripts ws={ws} repo="app" onChange={noop} confirm={confirm} api={api} />);

    fireEvent.click(await screen.findByRole("button", { name: "Add scripts" }));
    fireEvent.change(screen.getByLabelText(/^Setup/), { target: { value: "make deps" } });
    fireEvent.click(screen.getByRole("button", { name: "Save scripts" }));

    expect(await screen.findByRole("button", { name: "Run setup" })).toBeTruthy();
    expect(confirm).toHaveBeenCalled();
    expect(api.save).toHaveBeenCalledWith(2, { setup: "make deps", dev: "", test: "", cleanup: "" });
  });

  it("shows untrusted scripts to review and trusts that exact version", async () => {
    const api = fakeApi(file);
    render(<Scripts ws={ws} repo="app" onChange={noop} api={api} />);

    expect((await screen.findByText(/pnpm test/, { selector: "pre" })).textContent).toBe(file.content);
    expect(screen.queryByRole("button", { name: "Run test" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Trust these scripts" }));

    expect(await screen.findByRole("button", { name: "Run test" })).toBeTruthy();
    expect(api.trust).toHaveBeenCalledWith(2, "h1");
    // Only scripts the file has get a button.
    expect(screen.queryByRole("button", { name: "Run dev" })).toBeNull();
  });

  it("runs a script, and offers to stop the one running", async () => {
    const api = fakeApi({ ...file, trusted: true });
    const onChange = vi.fn(noop);
    const { rerender } = render(<Scripts ws={ws} repo="app" onChange={onChange} api={api} />);

    fireEvent.click(await screen.findByRole("button", { name: "Run test" }));
    await vi.waitFor(() => expect(onChange).toHaveBeenCalled());
    expect(api.run).toHaveBeenCalledWith(4, "test");

    rerender(<Scripts ws={{ ...ws, script: { name: "setup", running: true, queued: "claude" } }} repo="app" onChange={onChange} api={api} />);
    expect(screen.getByText("Setup is running. claude starts when it ends.")).toBeTruthy();
    expect((screen.getByRole("button", { name: "Run test" }) as HTMLButtonElement).disabled).toBe(true);
    fireEvent.click(screen.getByRole("button", { name: "Stop setup" }));
    await vi.waitFor(() => expect(api.stop).toHaveBeenCalledWith(4));
  });

  it("shows what is wrong in a broken file", async () => {
    const api = fakeApi({ ...none, exists: true, error: '.tessaly/scripts.toml: unknown key "build"' });
    render(<Scripts ws={ws} repo="app" onChange={noop} api={api} />);
    expect((await screen.findByRole("alert")).textContent).toContain("unknown key");
  });
});
