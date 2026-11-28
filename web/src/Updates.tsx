// SPDX-License-Identifier: Apache-2.0
import { useState } from "react";
import { dismissedVersion, dismissVersion, safeChangelog, type UpdateStatus, type UpdatesApi } from "./updatesApi";

// UpdateNotice says a newer release exists. It never blocks anything: it
// sits above the tabs until dismissed for that version.
export function UpdateNotice({ status }: { status: UpdateStatus | null }) {
  const [dismissed, setDismissed] = useState(dismissedVersion);
  if (!status?.available || dismissed === status.latest) return null;
  const changelog = safeChangelog(status.changelogUrl);
  return (
    <div role="status" className="notice update-notice">
      <p>
        {status.channel === "nightly"
          ? `A new nightly build (${status.latest}) is available. You run ${status.current}.`
          : `Tessaly ${status.latest} is available. You run ${status.current}.`}{" "}
        {changelog && (
          <a href={changelog} target="_blank" rel="noopener noreferrer">
            See what changed
          </a>
        )}
      </p>
      <button
        type="button"
        onClick={() => {
          dismissVersion(status.latest);
          setDismissed(status.latest);
        }}
      >
        Dismiss
      </button>
    </div>
  );
}

// UpdateSettings turns the daily check for new releases on or off.
export function UpdateSettings({
  api,
  status,
  onChange,
}: {
  api: UpdatesApi;
  status: UpdateStatus | null;
  onChange: (s: UpdateStatus) => void;
}) {
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);

  async function toggle(on: boolean) {
    if (status === null) return;
    // Show the switch moved at once, and put it back if saving fails.
    const before = status;
    onChange({ ...status, enabled: on, available: on && status.available });
    setSaving(true);
    setError(null);
    try {
      onChange(await api.setEnabled(on));
    } catch (err) {
      onChange(before);
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  }

  return (
    <section aria-labelledby="updates-title">
      <h2 id="updates-title">Updates</h2>
      <label className="toggle">
        <input
          type="checkbox"
          checked={status?.enabled ?? false}
          disabled={status === null || status.locked || saving}
          onChange={(e) => void toggle(e.target.checked)}
        />
        Tell me when a new version is out
      </label>
      <p className="hint">
        {status?.locked
          ? "Turned off in config.toml with check = false."
          : `Once a day, Tessaly reads the public release list on GitHub. It sends nothing about you or this machine. Channel: ${status?.channel ?? "stable"}, set in config.toml.`}
      </p>
      {error && <p role="alert">{error}</p>}
    </section>
  );
}
