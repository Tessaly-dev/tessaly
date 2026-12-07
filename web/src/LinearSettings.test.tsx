// SPDX-License-Identifier: Apache-2.0
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { IssuesApi, LinearStatus } from "./issuesApi";
import { LinearSettings } from "./LinearSettings";
import type { PasskeyApi } from "./passkey";

afterEach(cleanup);

function fakeApi(start: LinearStatus) {
  let s = start;
  const calls: string[] = [];
  const api: IssuesApi = {
    list: async () => [],
    get: async () => Promise.reject(new Error("unused")),
    linear: async () => s,
    setLinear: async (enabled, team) => {
      calls.push(`set ${enabled} ${team}`);
      s = { ...s, enabled, team };
      return s;
    },
    setLinearKey: async (key) => {
      calls.push(`key ${key}`);
      s = { ...s, hasKey: true };
      return s;
    },
    removeLinearKey: async () => {
      calls.push("remove");
      s = { ...s, hasKey: false };
      return s;
    },
  };
  return { api, calls };
}

function passkeys(fresh: boolean) {
  const verify = vi.fn(async () => undefined);
  const api = {
    list: async () => ({ passkeys: [{ id: 1 }], fresh, origin: "" }),
    verify,
  } as unknown as PasskeyApi;
  return { api, verify };
}

describe("LinearSettings", () => {
  it("turns Linear on after a passkey check, then saves a key it never shows again", async () => {
    const { api, calls } = fakeApi({ enabled: false, team: "", hasKey: false });
    const pk = passkeys(false);
    render(<LinearSettings api={api} passkeys={pk.api} />);

    const toggle = (await screen.findByRole("checkbox", { name: "Turn on Linear issues" })) as HTMLInputElement;
    await waitFor(() => expect(toggle.disabled).toBe(false));
    fireEvent.click(toggle);
    expect(await screen.findByRole("status")).toHaveProperty("textContent", "Linear is on.");
    expect(pk.verify).toHaveBeenCalledTimes(1);

    const key = screen.getByLabelText("API key") as HTMLInputElement;
    expect(key.type).toBe("password");
    fireEvent.change(key, { target: { value: " lin_api_secret " } });
    fireEvent.click(screen.getByRole("button", { name: "Save key" }));
    expect(await screen.findByText("API key saved.")).toBeTruthy();
    expect(key.value).toBe("");
    expect(key.placeholder).toMatch(/^Saved/);

    fireEvent.change(screen.getByLabelText("Team key (optional)"), { target: { value: "ENG" } });
    fireEvent.click(screen.getByRole("button", { name: "Save team" }));
    expect(await screen.findByText("Team saved.")).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "Remove key" }));
    expect(await screen.findByText("API key removed.")).toBeTruthy();
    expect(calls).toEqual(["set true ", "key lin_api_secret", "set true ENG", "remove"]);
  });

  it("shows the daemon's error", async () => {
    const { api } = fakeApi({ enabled: true, team: "", hasKey: false });
    api.setLinearKey = async () => Promise.reject(new Error("that does not look like a Linear API key"));
    render(<LinearSettings api={api} passkeys={passkeys(true).api} />);
    fireEvent.change(await screen.findByLabelText("API key"), { target: { value: "x" } });
    fireEvent.click(screen.getByRole("button", { name: "Save key" }));
    expect(await screen.findByRole("alert")).toHaveProperty("textContent", "that does not look like a Linear API key");
  });
});
