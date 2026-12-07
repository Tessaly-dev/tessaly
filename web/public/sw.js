// SPDX-License-Identifier: Apache-2.0
// Tessaly's service worker. It only shows push notifications and opens the
// workspace you click. It caches nothing and never reads the API.

self.addEventListener("push", (event) => {
  let m = {};
  try {
    m = event.data ? event.data.json() : {};
  } catch {
    // Show the default text.
  }
  const title = typeof m.title === "string" && m.title ? m.title : "Tessaly";
  const body = typeof m.body === "string" ? m.body : "A workspace needs you";
  const tag = typeof m.tag === "string" && m.tag ? m.tag : "tessaly";
  const workspace = Number.isSafeInteger(m.workspace) && m.workspace > 0 ? m.workspace : 0;
  event.waitUntil(
    self.clients.matchAll({ type: "window", includeUncontrolled: true }).then((list) => {
      // Stay quiet while you are looking at Tessaly.
      const watching = list.some((c) => c.focused && c.visibilityState === "visible");
      return self.registration.showNotification(title, {
        body,
        tag,
        icon: "/icon-192.png",
        silent: watching,
        renotify: !watching,
        data: { workspace },
      });
    }),
  );
});

self.addEventListener("notificationclick", (event) => {
  event.notification.close();
  const workspace = event.notification.data?.workspace ?? 0;
  event.waitUntil(
    self.clients.matchAll({ type: "window", includeUncontrolled: true }).then((list) => {
      const open = list.find((c) => new URL(c.url).origin === self.location.origin);
      if (open) {
        if (workspace) open.postMessage({ type: "tessaly:open", workspace });
        return open.focus();
      }
      return self.clients.openWindow(workspace ? `/?workspace=${workspace}` : "/");
    }),
  );
});
