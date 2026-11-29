// SPDX-License-Identifier: Apache-2.0
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { CommandBar, matches, type Command } from "./CommandBar";

afterEach(cleanup);

describe("matches", () => {
  it("needs every word, in any order and case", () => {
    expect(matches("Fix login", "fix")).toBe(true);
    expect(matches("Fix login", "LOG fi")).toBe(true);
    expect(matches("Fix login", "fix dark")).toBe(false);
    expect(matches("Fix login", "  ")).toBe(true);
  });
});

describe("CommandBar", () => {
  function setup() {
    const ran: string[] = [];
    const onClose = vi.fn();
    const cmd = (id: string, group: string, label: string): Command => ({ id, group, label, run: () => ran.push(id) });
    render(
      <CommandBar
        commands={[cmd("home", "Go to", "Home"), cmd("repos", "Go to", "Repositories"), cmd("ws", "Workspaces", "Fix login")]}
        onClose={onClose}
      />,
    );
    return { ran, onClose, search: screen.getByRole("combobox") };
  }
  const selected = () => screen.getAllByRole("option").find((o) => o.getAttribute("aria-selected") === "true")?.textContent;

  it("focuses the search and moves with the arrow keys", () => {
    const { ran, onClose, search } = setup();
    expect(document.activeElement).toBe(search);
    expect(selected()).toBe("Home");
    fireEvent.keyDown(search, { key: "ArrowDown" });
    expect(selected()).toBe("Repositories");
    fireEvent.keyDown(search, { key: "ArrowUp" });
    fireEvent.keyDown(search, { key: "ArrowUp" });
    expect(selected()).toBe("Fix login");
    fireEvent.keyDown(search, { key: "Enter" });
    expect(ran).toEqual(["ws"]);
    expect(onClose).toHaveBeenCalled();
  });

  it("filters as you type, and says when nothing matches", () => {
    const { ran, search } = setup();
    fireEvent.change(search, { target: { value: "rep" } });
    expect(screen.getAllByRole("option").map((o) => o.textContent)).toEqual(["Repositories"]);
    fireEvent.click(screen.getByRole("option"));
    expect(ran).toEqual(["repos"]);

    fireEvent.change(search, { target: { value: "nothing" } });
    expect(screen.queryAllByRole("option")).toHaveLength(0);
    expect(screen.getByText("No matches")).toBeTruthy();
    fireEvent.keyDown(search, { key: "Enter" });
    expect(ran).toEqual(["repos"]);
  });

  it("closes on Escape", () => {
    const { onClose, search } = setup();
    fireEvent.keyDown(search, { key: "Escape" });
    expect(onClose).toHaveBeenCalled();
  });
});
