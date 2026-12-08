// SPDX-License-Identifier: Apache-2.0
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { PermissionSettings } from "./Permissions";
import type { PermissionMode, PermissionsApi } from "./permissionsApi";

afterEach(cleanup);

function fakeApi(start: PermissionMode = "supervised") {
  let cur = start;
  return {
    getDefault: vi.fn(async () => cur),
    setDefault: vi.fn(async (m: PermissionMode) => (cur = m)),
    setWorkspace: vi.fn(),
  } satisfies PermissionsApi;
}

describe("PermissionSettings", () => {
  it("shows and saves the default mode", async () => {
    const api = fakeApi();
    const confirm = vi.fn(async () => {});
    render(<PermissionSettings api={api} confirm={confirm} />);
    const select = screen.getByLabelText("New workspaces start in") as HTMLSelectElement;
    await waitFor(() => expect(select.value).toBe("supervised"));
    expect(screen.getByText(/asks you before it edits a file/)).toBeTruthy();

    fireEvent.change(select, { target: { value: "auto-edit" } });
    await waitFor(() => expect(select.value).toBe("auto-edit"));
    expect(api.setDefault).toHaveBeenCalledWith("auto-edit");
    expect(confirm).not.toHaveBeenCalled();

    fireEvent.change(select, { target: { value: "full" } });
    await waitFor(() => expect(select.value).toBe("full"));
    expect(confirm).toHaveBeenCalledOnce();
  });

  it("shows the daemon's error and keeps the old mode", async () => {
    const api = fakeApi();
    api.setDefault.mockRejectedValueOnce(new Error("confirm with one of your passkeys first"));
    render(<PermissionSettings api={api} />);
    const select = screen.getByLabelText("New workspaces start in") as HTMLSelectElement;
    await waitFor(() => expect(select.value).toBe("supervised"));
    fireEvent.change(select, { target: { value: "full" } });
    expect((await screen.findByRole("alert")).textContent).toBe("confirm with one of your passkeys first");
    expect(select.value).toBe("supervised");
  });
});
