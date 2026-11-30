// SPDX-License-Identifier: Apache-2.0
import { afterEach, describe, expect, it } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { UpdateNotice, UpdateSettings } from "./Updates";
import type { UpdateStatus, UpdatesApi } from "./updatesApi";

afterEach(() => {
  cleanup();
  window.localStorage.clear();
});

const newer: UpdateStatus = {
  enabled: true,
  locked: false,
  channel: "stable",
  current: "v0.1.0",
  latest: "v0.2.0",
  available: true,
  changelogUrl: "https://tessaly.dev/changelog/#v0.2.0",
};

describe("UpdateNotice", () => {
  it("names the new version and links to the changelog", () => {
    render(<UpdateNotice status={newer} />);
    expect(screen.getByRole("status").textContent).toContain("Tessaly v0.2.0 is available. You run v0.1.0.");
    const link = screen.getByRole("link", { name: "See what changed" });
    expect(link.getAttribute("href")).toBe("https://tessaly.dev/changelog/#v0.2.0");
    expect(link.getAttribute("rel")).toBe("noopener noreferrer");
  });

  it("shows nothing when no update is available", () => {
    render(<UpdateNotice status={{ ...newer, available: false }} />);
    expect(screen.queryByRole("status")).toBeNull();
    cleanup();
    render(<UpdateNotice status={null} />);
    expect(screen.queryByRole("status")).toBeNull();
  });

  it("stays dismissed for that version only", () => {
    render(<UpdateNotice status={newer} />);
    fireEvent.click(screen.getByRole("button", { name: "Dismiss" }));
    expect(screen.queryByRole("status")).toBeNull();
    cleanup();
    render(<UpdateNotice status={newer} />);
    expect(screen.queryByRole("status")).toBeNull();
    cleanup();
    render(<UpdateNotice status={{ ...newer, latest: "v0.2.1", changelogUrl: "https://tessaly.dev/changelog/#v0.2.1" }} />);
    expect(screen.getByRole("status").textContent).toContain("v0.2.1");
  });

  it("names a nightly build by its commit and links to the nightly release", () => {
    render(
      <UpdateNotice
        status={{ ...newer, channel: "nightly", current: "v0.0.0-nightly.20261127.0123456", latest: "abc1234",
          changelogUrl: "https://github.com/Tessaly-dev/tessaly/releases?q=nightly&expanded=true" }}
      />,
    );
    expect(screen.getByRole("status").textContent).toContain("A new nightly build (abc1234) is available.");
    expect(screen.getByRole("link").getAttribute("href")).toBe("https://github.com/Tessaly-dev/tessaly/releases?q=nightly&expanded=true");
  });

  it("drops a link that does not point at the changelog", () => {
    render(<UpdateNotice status={{ ...newer, changelogUrl: "https://evil.example/changelog/" }} />);
    expect(screen.getByRole("status")).toBeTruthy();
    expect(screen.queryByRole("link")).toBeNull();
  });
});

describe("UpdateSettings", () => {
  it("turns checks off and passes the new status up", async () => {
    const calls: boolean[] = [];
    const api: UpdatesApi = {
      status: async () => newer,
      setEnabled: async (on) => {
        calls.push(on);
        return { ...newer, enabled: on, available: false };
      },
    };
    let seen: UpdateStatus | null = null;
    render(<UpdateSettings api={api} status={newer} onChange={(s) => (seen = s)} />);
    const box = screen.getByRole("checkbox", { name: "Tell me when a new version is out" }) as HTMLInputElement;
    expect(box.checked).toBe(true);
    fireEvent.click(box);
    await waitFor(() => expect(calls).toEqual([false]));
    await waitFor(() => expect(seen).not.toBeNull());
    expect(seen!.enabled).toBe(false);
  });

  it("is locked when config.toml turned checks off", () => {
    const api: UpdatesApi = { status: async () => newer, setEnabled: async () => newer };
    render(<UpdateSettings api={api} status={{ ...newer, enabled: false, locked: true }} onChange={() => undefined} />);
    const box = screen.getByRole("checkbox") as HTMLInputElement;
    expect(box.disabled).toBe(true);
    expect(screen.getByText(/Turned off in config.toml/)).toBeTruthy();
  });

  it("shows the daemon's error", async () => {
    const api: UpdatesApi = {
      status: async () => newer,
      setEnabled: async () => Promise.reject(new Error("internal error")),
    };
    const seen: boolean[] = [];
    render(<UpdateSettings api={api} status={newer} onChange={(s) => seen.push(s.enabled)} />);
    fireEvent.click(screen.getByRole("checkbox"));
    expect((await screen.findByRole("alert")).textContent).toBe("internal error");
    // The switch moves at once, then goes back.
    expect(seen).toEqual([false, true]);
  });
});
