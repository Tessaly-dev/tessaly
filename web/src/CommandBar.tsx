// SPDX-License-Identifier: Apache-2.0
import { useEffect, useRef, useState, type KeyboardEvent } from "react";

export type Command = {
  id: string;
  label: string;
  group: string;
  // keys shows the shortcut beside the command, such as ["G", "H"].
  keys?: string[];
  // hint is a short muted note, such as a workspace's status.
  hint?: string;
  run: () => void;
};

// matches reports whether every word of the query is in the label, in any
// order and any case. "fix log" finds "Fix login".
export function matches(label: string, query: string): boolean {
  const text = label.toLowerCase();
  return query
    .toLowerCase()
    .split(/\s+/)
    .filter(Boolean)
    .every((w) => text.includes(w));
}

type Props = {
  commands: Command[];
  onClose: () => void;
};

// CommandBar finds a command or a workspace by name. Arrow keys move,
// Enter runs, Escape closes.
export function CommandBar({ commands, onClose }: Props) {
  const [query, setQuery] = useState("");
  const [active, setActive] = useState(0);
  const input = useRef<HTMLInputElement>(null);
  const shown = commands.filter((c) => matches(`${c.label} ${c.hint ?? ""}`, query));
  const current = Math.min(active, Math.max(shown.length - 1, 0));

  useEffect(() => {
    input.current?.focus();
  }, []);

  useEffect(() => {
    document.getElementById(`cmd-${shown[current]?.id}`)?.scrollIntoView?.({ block: "nearest" });
  }, [current, shown]);

  function run(c: Command | undefined) {
    if (!c) return;
    onClose();
    c.run();
  }

  function onKey(e: KeyboardEvent) {
    if (e.key === "ArrowDown") {
      e.preventDefault();
      setActive((current + 1) % Math.max(shown.length, 1));
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      setActive((current - 1 + shown.length) % Math.max(shown.length, 1));
    } else if (e.key === "Enter") {
      e.preventDefault();
      run(shown[current]);
    } else if (e.key === "Escape") {
      e.preventDefault();
      onClose();
    }
  }

  let lastGroup = "";
  return (
    <div className="overlay" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div role="dialog" aria-modal="true" aria-label="Command bar" className="palette" onKeyDown={onKey}>
        <input
          ref={input}
          role="combobox"
          aria-expanded="true"
          aria-controls="cmd-list"
          aria-activedescendant={shown[current] ? `cmd-${shown[current].id}` : undefined}
          aria-label="Search commands and workspaces"
          placeholder="Type a command or search workspaces..."
          value={query}
          onChange={(e) => {
            setQuery(e.target.value);
            setActive(0);
          }}
        />
        <ul id="cmd-list" role="listbox" aria-label="Results">
          {shown.length === 0 && <li className="palette-empty">No matches</li>}
          {shown.map((c, i) => {
            const head = c.group !== lastGroup ? c.group : null;
            lastGroup = c.group;
            return (
              <li key={c.id} role="presentation">
                {head && (
                  <div className="palette-group" aria-hidden="true">
                    {head}
                  </div>
                )}
                <div
                  id={`cmd-${c.id}`}
                  role="option"
                  aria-selected={i === current}
                  className="palette-item"
                  onMouseMove={() => setActive(i)}
                  onClick={() => run(c)}
                >
                  <span>{c.label}</span>
                  {c.hint && <span className="muted">{c.hint}</span>}
                  {c.keys && (
                    <span className="keys" aria-hidden="true">
                      {c.keys.map((k) => (
                        <kbd key={k}>{k}</kbd>
                      ))}
                    </span>
                  )}
                </div>
              </li>
            );
          })}
        </ul>
        <p className="palette-foot" aria-hidden="true">
          <kbd>↑</kbd>
          <kbd>↓</kbd> to move <kbd>Enter</kbd> to open <kbd>Esc</kbd> to close
        </p>
      </div>
    </div>
  );
}

export const shortcuts: { keys: string[]; label: string }[] = [
  { keys: ["Ctrl", "K"], label: "Open the command bar (⌘K on a Mac)" },
  { keys: ["/"], label: "Open the command bar" },
  { keys: ["C"], label: "New workspace (N works too)" },
  { keys: ["G", "H"], label: "Go to Home" },
  { keys: ["G", "B"], label: "Go to the board" },
  { keys: ["G", "R"], label: "Go to Repositories" },
  { keys: ["G", "S"], label: "Go to Settings" },
  { keys: ["?"], label: "Show keyboard shortcuts" },
  { keys: ["Esc"], label: "Close a dialog" },
];

// Shortcuts lists the keyboard shortcuts.
export function Shortcuts({ onClose }: { onClose: () => void }) {
  const close = useRef<HTMLButtonElement>(null);
  useEffect(() => close.current?.focus(), []);
  return (
    <div className="overlay" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div
        role="dialog"
        aria-modal="true"
        aria-labelledby="keys-title"
        className="palette keys-dialog"
        onKeyDown={(e) => e.key === "Escape" && onClose()}
      >
        <div className="keys-head">
          <h2 id="keys-title">Keyboard shortcuts</h2>
          <button ref={close} type="button" className="ghost" onClick={onClose}>
            Close
          </button>
        </div>
        <dl className="keys-list">
          {shortcuts.map((s) => (
            <div key={s.label}>
              <dt>{s.label}</dt>
              <dd>
                {s.keys.map((k) => (
                  <kbd key={k}>{k}</kbd>
                ))}
              </dd>
            </div>
          ))}
        </dl>
      </div>
    </div>
  );
}
