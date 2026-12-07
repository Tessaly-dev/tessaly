// SPDX-License-Identifier: Apache-2.0
import { describe, expect, it } from "vitest";
import { browserLabel, fromBase64Url, openTarget, pushApi, support } from "./pushApi";

const ua = {
  chromeMac:
    "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36",
  edgeWin:
    "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36 Edg/143.0.0.0",
  firefoxLinux: "Mozilla/5.0 (X11; Linux x86_64; rv:146.0) Gecko/20100101 Firefox/146.0",
  chromeAndroid:
    "Mozilla/5.0 (Linux; Android 15; Pixel 9) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Mobile Safari/537.36",
  safariIphone:
    "Mozilla/5.0 (iPhone; CPU iPhone OS 19_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/19.1 Mobile/15E148 Safari/604.1",
};

describe("browserLabel", () => {
  it("names the browser and system", () => {
    expect(browserLabel(ua.chromeMac)).toBe("Chrome on macOS");
    expect(browserLabel(ua.edgeWin)).toBe("Edge on Windows");
    expect(browserLabel(ua.firefoxLinux)).toBe("Firefox on Linux");
    expect(browserLabel(ua.chromeAndroid)).toBe("Chrome on Android");
    expect(browserLabel(ua.safariIphone)).toBe("Safari on iPhone");
    expect(browserLabel("curl/8")).toBe("Browser");
  });
});

describe("fromBase64Url", () => {
  it("decodes unpadded base64url", () => {
    expect([...fromBase64Url("_-8")]).toEqual([0xff, 0xef]);
    expect([...fromBase64Url("AQID")]).toEqual([1, 2, 3]);
  });
});

describe("openTarget", () => {
  it("takes only positive whole numbers", () => {
    expect(openTarget("7")).toBe(7);
    expect(openTarget(3)).toBe(3);
    for (const bad of [null, "", "0", "-1", "1.5", "abc", "javascript:x", {}]) expect(openTarget(bad)).toBeNull();
  });
});

describe("support", () => {
  const nav = (userAgent: string, extra: object = {}) =>
    ({ userAgent, maxTouchPoints: 0, serviceWorker: {}, ...extra }) as unknown as Navigator;
  const win = (secure: boolean, extra: object = {}) =>
    ({ isSecureContext: secure, PushManager: class {}, Notification: class {}, ...extra }) as unknown as Window;

  it("needs a secure context", () => {
    expect(support(win(false), nav(ua.chromeMac))).toEqual({ ok: false, reason: "insecure" });
  });

  it("asks iPhone users to add Tessaly to the Home Screen", () => {
    const w = { isSecureContext: true, matchMedia: () => ({ matches: false }) } as unknown as Window;
    expect(support(w, nav(ua.safariIphone))).toEqual({ ok: false, reason: "ios-home-screen" });
  });

  it("needs a service worker and the Push API", () => {
    expect(support(win(true), { userAgent: ua.firefoxLinux, maxTouchPoints: 0 } as Navigator)).toEqual({
      ok: false,
      reason: "unsupported",
    });
  });
});

describe("pushApi", () => {
  it("lists, removes and tests through the daemon", async () => {
    const calls: string[] = [];
    const fetcher = (async (input: RequestInfo | URL, init?: RequestInit) => {
      calls.push(`${init?.method ?? "GET"} ${String(input)}`);
      if (String(input).endsWith("/test")) return new Response(JSON.stringify({ sent: 2 }));
      if (init?.method === "DELETE") return new Response(null, { status: 204 });
      return new Response(JSON.stringify({ publicKey: "k", browsers: [] }));
    }) as typeof fetch;
    const api = pushApi(fetcher);
    expect((await api.status()).publicKey).toBe("k");
    await api.remove(4);
    expect(await api.test()).toBe(2);
    expect(calls).toEqual(["GET /api/v1/push", "DELETE /api/v1/push/browsers/4", "POST /api/v1/push/test"]);
  });

  it("shows the daemon's error", async () => {
    const fetcher = (async () =>
      new Response(JSON.stringify({ error: "The push service did not take the test" }), { status: 502 })) as typeof fetch;
    await expect(pushApi(fetcher).test()).rejects.toThrow("The push service did not take the test");
  });
});
