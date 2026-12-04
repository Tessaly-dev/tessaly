// SPDX-License-Identifier: Apache-2.0
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { Prices } from "./Prices";
import type { Price, PriceEntry, PricesApi } from "./pricesApi";

afterEach(cleanup);

const opus: Price = { input: 4, output: 20, cache_read: 0.2, cache_write: 5 };

function fakePrices(start: PriceEntry[]) {
  let rows = [...start];
  const defaults = new Map(start.filter((r) => r.source === "default").map((r) => [r.model, r.price]));
  const api: PricesApi = {
    list: vi.fn(async () => rows),
    set: vi.fn(async (model: string, price: Price) => {
      const entry: PriceEntry = {
        model,
        price,
        source: "ui",
        default: defaults.has(model),
      };
      rows = [...rows.filter((r) => r.model !== model), entry].sort((a, b) => a.model.localeCompare(b.model));
      return rows;
    }),
    remove: vi.fn(async (model: string) => {
      const p = defaults.get(model);
      rows = rows
        .filter((r) => r.model !== model)
        .concat(p ? [{ model, price: p, source: "default" as const, default: true }] : [])
        .sort((a, b) => a.model.localeCompare(b.model));
      return rows;
    }),
  };
  return api;
}

describe("Prices", () => {
  it("changes a built-in price and resets it", async () => {
    const api = fakePrices([
      {
        model: "claude-opus-5-5",
        price: opus,
        source: "default",
        default: true,
      },
    ]);
    render(<Prices api={api} />);
    const input = await screen.findByLabelText("Output price for claude-opus-5-5");
    expect(input).toHaveProperty("value", "20");
    expect(screen.queryByRole("button", { name: "Reset claude-opus-5-5" })).toBeNull();

    fireEvent.change(input, { target: { value: "18" } });
    fireEvent.click(screen.getByRole("button", { name: "Save claude-opus-5-5" }));
    await waitFor(() =>
      expect(api.set).toHaveBeenCalledWith("claude-opus-5-5", {
        ...opus,
        output: 18,
      }),
    );
    expect(await screen.findByText("changed")).toBeTruthy();

    fireEvent.click(await screen.findByRole("button", { name: "Reset claude-opus-5-5" }));
    await waitFor(() => expect(api.remove).toHaveBeenCalledWith("claude-opus-5-5"));
    await waitFor(() =>
      expect(screen.getByLabelText("Output price for claude-opus-5-5")).toHaveProperty("value", "20"),
    );
  });

  it("adds and removes a model", async () => {
    const api = fakePrices([]);
    render(<Prices api={api} />);
    fireEvent.change(await screen.findByLabelText("Model name"), {
      target: { value: "my-model" },
    });
    fireEvent.change(screen.getByLabelText("Input, dollars per million tokens"), { target: { value: "1" } });
    fireEvent.change(screen.getByLabelText("Output, dollars per million tokens"), { target: { value: "2" } });
    fireEvent.change(screen.getByLabelText("Cache read, dollars per million tokens"), { target: { value: "0.1" } });
    fireEvent.change(screen.getByLabelText("Cache write, dollars per million tokens"), { target: { value: "1.25" } });
    fireEvent.click(screen.getByRole("button", { name: "Add price" }));
    await waitFor(() =>
      expect(api.set).toHaveBeenCalledWith("my-model", {
        input: 1,
        output: 2,
        cache_read: 0.1,
        cache_write: 1.25,
      }),
    );
    fireEvent.click(await screen.findByRole("button", { name: "Remove my-model" }));
    await waitFor(() => expect(screen.queryByText("my-model")).toBeNull());
  });

  it("leaves prices from config.toml read-only", async () => {
    const api = fakePrices([{ model: "team-model", price: opus, source: "config", default: false }]);
    render(<Prices api={api} />);
    expect(await screen.findByLabelText("Input price for team-model")).toHaveProperty("disabled", true);
    expect(screen.getByText("Set in config.toml")).toBeTruthy();
  });

  it("shows an error from the daemon", async () => {
    const api = fakePrices([]);
    api.set = vi.fn(async () => {
      throw new Error("prices must be between 0 and 10000");
    });
    render(<Prices api={api} />);
    fireEvent.change(await screen.findByLabelText("Model name"), {
      target: { value: "x" },
    });
    for (const f of ["Input", "Output", "Cache read", "Cache write"]) {
      fireEvent.change(screen.getByLabelText(`${f}, dollars per million tokens`), { target: { value: "1" } });
    }
    fireEvent.click(screen.getByRole("button", { name: "Add price" }));
    expect((await screen.findByRole("alert")).textContent).toContain("between 0 and 10000");
  });
});
