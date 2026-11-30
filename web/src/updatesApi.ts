// SPDX-License-Identifier: Apache-2.0
import { apiFetch, errorFrom } from "./http";

// UpdateStatus is what the daemon knows about new releases. The daemon does
// the check, so the browser never talks to GitHub.
export type UpdateStatus = {
  enabled: boolean;
  // locked is true when config.toml turned checks off.
  locked: boolean;
  channel: string;
  current: string;
  latest: string;
  available: boolean;
  changelogUrl: string;
};

export type UpdatesApi = {
  status(): Promise<UpdateStatus>;
  setEnabled(on: boolean): Promise<UpdateStatus>;
};

export function updatesApi(fetcher: typeof fetch = apiFetch): UpdatesApi {
  return {
    async status() {
      const res = await fetcher("/api/v1/updates", { headers: { Accept: "application/json" } });
      if (!res.ok) throw await errorFrom(res, "checking for updates");
      return (await res.json()) as UpdateStatus;
    },
    async setEnabled(on) {
      const res = await fetcher("/api/v1/updates", {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ enabled: on }),
      });
      if (!res.ok) throw await errorFrom(res, "saving the update setting");
      return (await res.json()) as UpdateStatus;
    },
  };
}

// The notice for a version stays hidden once dismissed in this browser.
const dismissedItem = "tessaly.updateDismissed";

export function dismissedVersion(): string | null {
  try {
    return window.localStorage.getItem(dismissedItem);
  } catch {
    return null;
  }
}

export function dismissVersion(version: string): void {
  try {
    window.localStorage.setItem(dismissedItem, version);
  } catch {
    // Without storage the notice comes back on the next load.
  }
}

// nightlyRelease lists the nightly pre-releases on GitHub.
export const nightlyRelease = "https://github.com/Tessaly-dev/tessaly/releases?q=nightly&expanded=true";

// safeChangelog returns url only when it points at the tessaly.dev changelog
// or the nightly releases. The daemon builds the link itself, and this check
// keeps it that way.
export function safeChangelog(url: string): string | null {
  if (url === nightlyRelease) return url;
  try {
    const u = new URL(url);
    return u.protocol === "https:" && u.host === "tessaly.dev" && u.pathname === "/changelog/" ? u.href : null;
  } catch {
    return null;
  }
}
