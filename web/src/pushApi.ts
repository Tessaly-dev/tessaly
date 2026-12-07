// SPDX-License-Identifier: Apache-2.0
import { apiFetch, errorFrom } from "./http";
import { recall, remember } from "./remember";

// PushBrowser is one browser that gets notifications. The daemon keeps its
// push address and keys to itself.
export type PushBrowser = { id: number; label: string; createdAt: string };

export type PushStatus = { publicKey: string; browsers: PushBrowser[] };

export type PushApi = {
  status(): Promise<PushStatus>;
  // turnOn asks for permission, subscribes this browser and returns its ID.
  turnOn(publicKey: string): Promise<number>;
  // turnOff unsubscribes this browser.
  turnOff(id: number): Promise<void>;
  remove(id: number): Promise<void>;
  test(): Promise<number>;
  // support says whether this browser can get notifications here, and why
  // not when it cannot.
  support(): Support;
  // thisBrowser is the ID of this browser in the list, if it is on.
  thisBrowser(): Promise<number | null>;
};

export type Support =
  | { ok: true }
  | { ok: false; reason: "insecure" | "ios-home-screen" | "unsupported" | "blocked" };

const idKey = "pushBrowser";

export function pushApi(fetcher: typeof fetch = apiFetch): PushApi {
  async function remove(id: number) {
    const res = await fetcher(`/api/v1/push/browsers/${encodeURIComponent(String(id))}`, { method: "DELETE" });
    if (!res.ok && res.status !== 404) throw await errorFrom(res, "removing the browser");
  }
  return {
    async status() {
      const res = await fetcher("/api/v1/push", { headers: { Accept: "application/json" } });
      if (!res.ok) throw await errorFrom(res, "loading notification settings");
      return (await res.json()) as PushStatus;
    },
    async turnOn(publicKey) {
      const permission = await Notification.requestPermission();
      if (permission !== "granted") {
        throw new Error("Your browser blocks notifications for this site. Allow them in the site settings, then try again.");
      }
      const reg = await navigator.serviceWorker.register("/sw.js");
      await navigator.serviceWorker.ready;
      // Start fresh, in case an old subscription used other keys.
      await (await reg.pushManager.getSubscription())?.unsubscribe();
      const sub = await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: fromBase64Url(publicKey) });
      const json = sub.toJSON();
      const res = await fetcher("/api/v1/push/browsers", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ endpoint: json.endpoint, keys: json.keys, label: browserLabel(navigator.userAgent) }),
      });
      if (!res.ok) {
        await sub.unsubscribe();
        throw await errorFrom(res, "turning on notifications");
      }
      const id = ((await res.json()) as PushBrowser).id;
      remember(idKey, String(id));
      return id;
    },
    async turnOff(id) {
      const reg = await navigator.serviceWorker.getRegistration("/");
      await (await reg?.pushManager.getSubscription())?.unsubscribe();
      remember(idKey, "");
      await remove(id);
    },
    remove,
    async test() {
      const res = await fetcher("/api/v1/push/test", { method: "POST" });
      if (!res.ok) throw await errorFrom(res, "sending a test notification");
      return ((await res.json()) as { sent: number }).sent;
    },
    support() {
      return support(window, navigator);
    },
    async thisBrowser() {
      const id = Number(recall(idKey));
      if (!Number.isInteger(id) || id <= 0 || !("serviceWorker" in navigator)) return null;
      const reg = await navigator.serviceWorker.getRegistration("/");
      return (await reg?.pushManager.getSubscription()) ? id : null;
    },
  };
}

// support checks what Web Push needs: a secure context (https, or
// localhost), a service worker and the Push API. On iPhone and iPad, Safari
// only offers push to an app added to the Home Screen.
export function support(w: Pick<Window, "isSecureContext"> & Partial<Window>, nav: Navigator): Support {
  if (!w.isSecureContext) return { ok: false, reason: "insecure" };
  const ios = /iPhone|iPad|iPod/.test(nav.userAgent) || (nav.userAgent.includes("Macintosh") && nav.maxTouchPoints > 1);
  const standalone = w.matchMedia?.("(display-mode: standalone)").matches ?? false;
  if (ios && !standalone && !("PushManager" in w)) return { ok: false, reason: "ios-home-screen" };
  if (!("serviceWorker" in nav) || !("PushManager" in w) || !("Notification" in w)) {
    return { ok: false, reason: "unsupported" };
  }
  if (typeof Notification !== "undefined" && Notification.permission === "denied") return { ok: false, reason: "blocked" };
  return { ok: true };
}

// browserLabel names a browser for the list, such as "Firefox on Linux".
export function browserLabel(ua: string): string {
  const browser = /Edg\//.test(ua)
    ? "Edge"
    : /Firefox\//.test(ua)
      ? "Firefox"
      : /Chrome\//.test(ua)
        ? "Chrome"
        : /Safari\//.test(ua)
          ? "Safari"
          : "Browser";
  const os = /Android/.test(ua)
    ? "Android"
    : /iPhone/.test(ua)
      ? "iPhone"
      : /iPad/.test(ua)
        ? "iPad"
        : /Mac OS X|Macintosh/.test(ua)
          ? "macOS"
          : /Windows/.test(ua)
            ? "Windows"
            : /Linux|X11/.test(ua)
              ? "Linux"
              : "";
  return os ? `${browser} on ${os}` : browser;
}

// fromBase64Url turns the daemon's public key into the bytes subscribe wants.
export function fromBase64Url(s: string): Uint8Array<ArrayBuffer> {
  const b64 = s.replace(/-/g, "+").replace(/_/g, "/") + "=".repeat((4 - (s.length % 4)) % 4);
  const bin = atob(b64);
  const out = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
  return out;
}

// openTarget reads the workspace a notification click asks to open, from
// the page address or a message from the service worker.
export function openTarget(value: unknown): number | null {
  const id = typeof value === "number" ? value : Number(value);
  return Number.isSafeInteger(id) && id > 0 ? id : null;
}
