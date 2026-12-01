// SPDX-License-Identifier: Apache-2.0
import { useEffect, useState, type FormEvent } from "react";
import type { Price, PriceEntry, PricesApi } from "./pricesApi";

type Props = { api: PricesApi };

const fields: { key: keyof Price; label: string }[] = [
  { key: "input", label: "Input" },
  { key: "output", label: "Output" },
  { key: "cache_read", label: "Cache read" },
  { key: "cache_write", label: "Cache write" },
];

type Draft = Record<keyof Price, string>;

const blank: Draft = { input: "", output: "", cache_read: "", cache_write: "" };

function toDraft(p: Price): Draft {
  return {
    input: String(p.input),
    output: String(p.output),
    cache_read: String(p.cache_read),
    cache_write: String(p.cache_write),
  };
}

function fromDraft(d: Draft): Price {
  return {
    input: Number(d.input),
    output: Number(d.output),
    cache_read: Number(d.cache_read),
    cache_write: Number(d.cache_write),
  };
}

// Prices shows the token price of each model, which Tessaly uses to
// estimate what an agent's turn cost. You can change any price, add a
// model, and go back to the built-in price. Prices from config.toml change
// only there.
export function Prices({ api }: Props) {
  const [rows, setRows] = useState<PriceEntry[] | null>(null);
  const [drafts, setDrafts] = useState<Record<string, Draft>>({});
  const [added, setAdded] = useState({ model: "", ...blank });
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    api
      .list()
      .then(setRows)
      .catch((err: unknown) => setError(errorText(err)));
  }, [api]);

  async function run(action: () => Promise<PriceEntry[]>): Promise<boolean> {
    setBusy(true);
    setError(null);
    try {
      setRows(await action());
      return true;
    } catch (err: unknown) {
      setError(errorText(err));
      return false;
    } finally {
      setBusy(false);
    }
  }

  async function save(model: string) {
    const draft = drafts[model];
    if (!draft) return;
    if (await run(() => api.set(model, fromDraft(draft)))) {
      setDrafts(({ [model]: _, ...rest }) => rest);
    }
  }

  async function add(e: FormEvent) {
    e.preventDefault();
    const { model, ...draft } = added;
    if (await run(() => api.set(model.trim(), fromDraft(draft)))) setAdded({ model: "", ...blank });
  }

  return (
    <section aria-labelledby="prices-title">
      <h2 id="prices-title">Model prices</h2>
      <p className="hint">
        Tessaly estimates what each agent turn cost from the tokens the agent reports and these prices, in US dollars
        per million tokens. A price also covers longer model names that start with it, such as dated versions. The
        built-in prices are list prices when this release was made, so change them if yours differ. Estimates are not a
        bill.
      </p>
      {rows === null && !error && <p>Loading...</p>}
      {rows && (
        <div className="prices-wrap">
          <table className="prices" aria-label="Model prices">
            <thead>
              <tr>
                <th scope="col">Model</th>
                {fields.map((f) => (
                  <th scope="col" key={f.key}>
                    {f.label}
                  </th>
                ))}
                <th scope="col">
                  <span className="sr-only">Actions</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {rows.map((r) => {
                const draft = drafts[r.model];
                const shown = draft ?? toDraft(r.price);
                const fixed = r.source === "config";
                return (
                  <tr key={r.model}>
                    <th scope="row">
                      <code>{r.model}</code>
                      {r.source === "ui" && r.default && <span className="hint"> changed</span>}
                    </th>
                    {fields.map((f) => (
                      <td key={f.key}>
                        <input
                          type="number"
                          min={0}
                          max={10000}
                          step="any"
                          aria-label={`${f.label} price for ${r.model}`}
                          value={shown[f.key]}
                          disabled={fixed || busy}
                          onChange={(e) =>
                            setDrafts({
                              ...drafts,
                              [r.model]: { ...shown, [f.key]: e.target.value },
                            })
                          }
                        />
                      </td>
                    ))}
                    <td>
                      {fixed && <span className="hint">Set in config.toml</span>}
                      {draft && (
                        <button
                          type="button"
                          disabled={busy}
                          aria-label={`Save ${r.model}`}
                          onClick={() => void save(r.model)}
                        >
                          Save
                        </button>
                      )}
                      {!fixed && !draft && r.source === "ui" && (
                        <button
                          type="button"
                          disabled={busy}
                          aria-label={`${r.default ? "Reset" : "Remove"} ${r.model}`}
                          onClick={() => void run(() => api.remove(r.model))}
                        >
                          {r.default ? "Reset" : "Remove"}
                        </button>
                      )}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}

      <h3>Add a model</h3>
      <form onSubmit={(e) => void add(e)} className="agent-form">
        <label>
          Model name
          <input
            value={added.model}
            onChange={(e) => setAdded({ ...added, model: e.target.value })}
            placeholder="claude-opus-5-5"
            maxLength={100}
            required
          />
        </label>
        {fields.map((f) => (
          <label key={f.key}>
            {f.label}, dollars per million tokens
            <input
              type="number"
              min={0}
              max={10000}
              step="any"
              value={added[f.key]}
              onChange={(e) => setAdded({ ...added, [f.key]: e.target.value })}
              required
            />
          </label>
        ))}
        <button type="submit" className="primary" disabled={busy}>
          Add price
        </button>
      </form>
      {error && <p role="alert">{error}</p>}
    </section>
  );
}

function errorText(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}
