// SPDX-License-Identifier: Apache-2.0
import { useEffect, useId, useState } from "react";
import { permissionModes, permissionsApi, type PermissionMode, type PermissionsApi } from "./permissionsApi";

// ModeSelect picks a permission mode and explains the one picked.
export function ModeSelect({
  value,
  onChange,
  label,
  disabled,
  empty,
}: {
  value: PermissionMode | "";
  onChange: (mode: PermissionMode | "") => void;
  label: string;
  disabled?: boolean;
  // empty, when set, offers "" as a choice with this label, such as the
  // default from Settings.
  empty?: string;
}) {
  const hint = useId();
  const picked = permissionModes.find((m) => m.mode === value);
  return (
    <>
      <label>
        {label}
        <select
          value={value}
          disabled={disabled}
          aria-describedby={hint}
          onChange={(e) => onChange(e.target.value as PermissionMode | "")}
        >
          {empty !== undefined && <option value="">{empty}</option>}
          {permissionModes.map((m) => (
            <option key={m.mode} value={m.mode}>
              {m.label}
            </option>
          ))}
        </select>
      </label>
      <span className="hint" id={hint}>
        {picked?.hint ?? "New workspaces start in the mode you pick in Settings."}
      </span>
    </>
  );
}

// setMode saves a mode, asking for a fresh passkey first when it turns on
// full access. It returns the error text, or null.
export async function setMode(save: () => Promise<unknown>, mode: PermissionMode, confirm?: () => Promise<void>): Promise<string | null> {
  try {
    if (mode === "full") await confirm?.();
    await save();
    return null;
  } catch (err) {
    return err instanceof Error ? err.message : String(err);
  }
}

// PermissionSettings sets the mode new workspaces start in.
export function PermissionSettings({ api = defaultApi, confirm }: { api?: PermissionsApi; confirm?: () => Promise<void> }) {
  const [mode, setModeState] = useState<PermissionMode | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    api.getDefault().then(setModeState, (err: unknown) => setError(err instanceof Error ? err.message : String(err)));
  }, [api]);

  async function change(next: PermissionMode) {
    setSaving(true);
    setError(null);
    const err = await setMode(async () => setModeState(await api.setDefault(next)), next, confirm);
    setError(err);
    setSaving(false);
  }

  return (
    <section aria-labelledby="permissions-title">
      <h2 id="permissions-title">Permissions</h2>
      <p className="hint">
        How much an agent may do before it asks you. New workspaces start in this mode, and you can change it in each workspace. Chat agents
        follow it at once. Claude Code, Codex CLI and Gemini CLI in a terminal follow it from their next start. Other terminal agents use their
        own settings.
      </p>
      <ModeSelect
        label="New workspaces start in"
        value={mode ?? ""}
        disabled={mode === null || saving}
        onChange={(m) => m && void change(m)}
      />
      {error && <p role="alert">{error}</p>}
    </section>
  );
}

const defaultApi = permissionsApi();
