// Shows alerts and opens the visit when one is tapped. It does not touch the app's own requests.
self.addEventListener("install", () => self.skipWaiting());
self.addEventListener("activate", (e) => e.waitUntil(self.clients.claim()));

// The photo needs our sign-in, so fetch it here. Without it the alert is still useful.
async function picture(path) {
  try {
    const r = await fetch(path, { credentials: "same-origin", redirect: "error", signal: AbortSignal.timeout(4000) });
    if (!r.ok || !(r.headers.get("content-type") || "").startsWith("image/")) return undefined;
    const bytes = new Uint8Array(await r.arrayBuffer());
    let s = "";
    for (let i = 0; i < bytes.length; i += 0x8000) s += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
    return "data:image/jpeg;base64," + btoa(s);
  } catch {
    return undefined;
  }
}

self.addEventListener("push", (e) => {
  let m = {};
  try {
    m = e.data.json();
  } catch {
    // browsers insist on a notification for every message
  }
  e.waitUntil((async () => {
    const image = m.image && "image" in Notification.prototype ? await picture(m.image) : undefined;
    await self.registration.showNotification(m.title || "Activity at the feeder", {
      body: m.body || "", icon: "/favicon.png", image, tag: m.visit || "test", data: { visit: m.visit },
    });
  })());
});

self.addEventListener("notificationclick", (e) => {
  e.notification.close();
  const visit = e.notification.data && e.notification.data.visit;
  const hash = visit ? "#visit=" + encodeURIComponent(visit) : "#settings";
  e.waitUntil((async () => {
    const open = await self.clients.matchAll({ type: "window" });
    if (open.length) {
      open[0].postMessage({ go: hash });
      return open[0].focus();
    }
    return self.clients.openWindow("/" + hash);
  })());
});
