// SPDX-License-Identifier: Apache-2.0
import type { Workspace } from "./workspaces";

export type CheckState = "pass" | "fail" | "pending";

const label: Record<CheckState, string> = {
  pass: "Checks passed",
  fail: "Checks failing",
  pending: "Checks running",
};

// Each state has its own shape, so it reads without colour too.
const shape: Record<CheckState, string> = {
  pass: "M2.5 6.2 5 8.6 9.5 3.6",
  fail: "M3 3l6 6M9 3 3 9",
  pending: "M6 2.5a3.5 3.5 0 1 1-3.5 3.5",
};

// checkStatus is the CI state of a workspace's open pull request, or null
// when it has no open pull request, no checks, or Tessaly has not asked yet.
export function checkStatus(ws: Workspace): { state: CheckState; label: string } | null {
  const c = ws.checks;
  if (!ws.prUrl || !c || ws.state === "archived") return null;
  if (c.prState && c.prState !== "open") return null;
  if (c.state !== "pass" && c.state !== "fail" && c.state !== "pending") return null;
  // The last known state stays when an update fails, so say it may be old.
  const text = c.error ? `${label[c.state]}, last update failed` : label[c.state];
  return { state: c.state, label: text };
}

// CheckDot shows a small icon for the CI state of a workspace's open pull
// request, and nothing otherwise.
export function CheckDot({ ws }: { ws: Workspace }) {
  const s = checkStatus(ws);
  if (!s) return null;
  return (
    <span className={`ci ci-${s.state}`} role="img" aria-label={s.label} title={s.label}>
      <svg viewBox="0 0 12 12" aria-hidden="true" focusable="false">
        <path d={shape[s.state]} />
      </svg>
    </span>
  );
}
