// SPDX-License-Identifier: Apache-2.0
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { Notifications } from "./Notifications";
import type { PushApi, PushStatus, Support } from "./pushApi";

afterEach(cleanup);

function fakeApi(over: Partial<PushApi> = {}, sup: Support = { ok: true }) {
  let status: PushStatus = { publicKey: "key", browsers: [] };
  let mine: number | null = null;
  const api: PushApi = {
    status: async () => status,
    thisBrowser: async () => mine,
    support: () => sup,
    turnOn: vi.fn(async () => {
      status = { ...status, browsers: [{ id: 1, label: "Chrome on Linux", createdAt: "2026-12-07T10:00:00Z" }] };
      mine = 1;
      return 1;
    }),
    turnOff: vi.fn(async () => {
      status = { ...status, browsers: [] };
      mine = null;
    }),
    remove: vi.fn(async () => undefined),
    test: vi.fn(async () => 1),
    ...over,
  };
  return api;
}

describe("Notifications", () => {
  it("turns on for this browser, sends a test and turns off", async () => {
    const api = fakeApi();
    render(<Notifications api={api} />);
    fireEvent.click(await screen.findByRole("button", { name: "Turn on for this browser" }));
    await screen.findByText("Chrome on Linux");
    expect(api.turnOn).toHaveBeenCalledWith("key");
    expect(screen.getByText(/this browser, added/)).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: "Send a test notification" }));
    expect((await screen.findByRole("status")).textContent).toBe("Sent a test to 1 browser.");

    fireEvent.click(screen.getByRole("button", { name: "Turn off for this browser" }));
    await screen.findByRole("button", { name: "Turn on for this browser" });
    expect(api.turnOff).toHaveBeenCalledWith(1);
    expect(screen.queryByText("Chrome on Linux")).toBeNull();
  });

  it("explains why a plain http address cannot get notifications", async () => {
    render(<Notifications api={fakeApi({}, { ok: false, reason: "insecure" })} />);
    expect(await screen.findByText(/only allow notifications on https or on localhost/)).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Turn on for this browser" })).toBeNull();
  });

  it("shows an error when permission is refused", async () => {
    const api = fakeApi({
      turnOn: vi.fn(async () => {
        throw new Error("Your browser blocks notifications for this site.");
      }),
    });
    render(<Notifications api={api} />);
    fireEvent.click(await screen.findByRole("button", { name: "Turn on for this browser" }));
    await waitFor(() => expect(screen.getByRole("alert").textContent).toContain("blocks notifications"));
  });
});
