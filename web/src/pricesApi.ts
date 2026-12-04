// SPDX-License-Identifier: Apache-2.0
import { apiFetch, errorFrom } from "./http";

// Price is what a model costs, in US dollars per million tokens.
export type Price = {
  input: number;
  output: number;
  cache_read: number;
  cache_write: number;
};

// PriceEntry is one row of the price table. source is "default" for a
// built-in price, "ui" for one set in Settings and "config" for one from
// config.toml, which changes only there. default is true when the model
// has a built-in price to go back to.
export type PriceEntry = {
  model: string;
  price: Price;
  source: "default" | "ui" | "config";
  default: boolean;
};

export type PricesApi = {
  list(): Promise<PriceEntry[]>;
  set(model: string, price: Price): Promise<PriceEntry[]>;
  remove(model: string): Promise<PriceEntry[]>;
};

export function pricesApi(fetcher: typeof fetch = apiFetch): PricesApi {
  async function send(method: string, path: string, action: string, body?: unknown): Promise<PriceEntry[]> {
    const res = await fetcher(path, {
      method,
      headers: body === undefined ? {} : { "Content-Type": "application/json" },
      body: body === undefined ? undefined : JSON.stringify(body),
    });
    if (!res.ok) throw await errorFrom(res, action);
    return (await res.json()) as PriceEntry[];
  }
  const path = (model: string) => `/api/v1/prices/${encodeURIComponent(model)}`;
  return {
    list: () => send("GET", "/api/v1/prices", "loading prices"),
    set: (model, price) => send("PUT", path(model), "saving the price", price),
    remove: (model) => send("DELETE", path(model), "removing the price"),
  };
}
