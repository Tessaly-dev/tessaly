// SPDX-License-Identifier: Apache-2.0
import { useEffect, useState, type KeyboardEvent, type ReactNode } from "react";

export type PickerRow = { key: string; label: string; title: string };

type Props<T> = {
  // label names the group, such as "Open issues", and what names the
  // things in it for the search box and the empty list, such as "issues".
  label: string;
  what: string;
  placeholder: string;
  // load lists the items that match q, or every open one for "". It runs
  // again when reloadKey changes.
  load: (q: string) => Promise<T[]>;
  reloadKey: string;
  row: (item: T) => PickerRow;
  // onPick may be async, such as reading the full issue. Its error shows.
  onPick: (item: T) => void | Promise<void>;
  onClose: () => void;
  // children go above the search box, such as a choice of source.
  children?: ReactNode;
};

// SearchPicker lists items with a search, for the new workspace form. It
// is not a form, since it sits inside that form, so Enter in the search
// box searches.
export function SearchPicker<T>({ label, what, placeholder, load, reloadKey, row, onPick, onClose, children }: Props<T>) {
  const [query, setQuery] = useState("");
  const [items, setItems] = useState<T[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  async function run(f: () => Promise<void>, clear: boolean) {
    setBusy(true);
    setError(null);
    try {
      await f();
    } catch (err: unknown) {
      if (clear) setItems(null);
      setError(err instanceof Error ? err.message : String(err));
    }
    setBusy(false);
  }
  const search = (q: string) => run(async () => setItems(await load(q)), true);

  useEffect(() => {
    setQuery("");
    void search("");
    // Load again only when what the list shows changes.
  }, [reloadKey]);

  function onKey(e: KeyboardEvent<HTMLInputElement>) {
    if (e.key === "Enter") {
      e.preventDefault();
      void search(query);
    }
  }

  return (
    <div className="issue-picker" role="group" aria-label={label}>
      {children}
      <div className="issue-search">
        <input
          type="search"
          aria-label={`Search ${what}`}
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          onKeyDown={onKey}
          placeholder={placeholder}
          maxLength={200}
        />
        <button type="button" disabled={busy} onClick={() => void search(query)}>
          Search
        </button>
        <button type="button" className="ghost" onClick={onClose}>
          Close
        </button>
      </div>
      {error && <p role="alert">{error}</p>}
      {items && items.length === 0 && <p className="hint">No open {what} found.</p>}
      {items && items.length > 0 && (
        <ul className="issue-list">
          {items.map((item) => {
            const r = row(item);
            return (
              <li key={r.key}>
                <button type="button" className="issue-row" disabled={busy} onClick={() => void run(async () => onPick(item), false)}>
                  <span className="muted">{r.label}</span> {r.title}
                </button>
              </li>
            );
          })}
        </ul>
      )}
    </div>
  );
}
