// The service worker of Schulkern: it shows a push and leads to what the push is about (slice 8A.5). It keeps no page and answers no request, so
// it never stands between the portal and the server.
self.addEventListener('install', () => self.skipWaiting());
self.addEventListener('activate', (event) => event.waitUntil(self.clients.claim()));

/** The page a push leads to: always one of this portal. */
function pageOf(url) {
  const page = new URL(typeof url === 'string' ? url : '/notifications', self.location.origin);
  return page.origin === self.location.origin ? page.pathname + page.search : '/notifications';
}

self.addEventListener('push', (event) => {
  let push = {};
  try {
    push = event.data ? event.data.json() : {};
  } catch {
    // A push that nobody can read still has to show something, else the browser ends the subscription.
  }
  event.waitUntil(
    self.registration.showNotification(push.title || 'Schulkern', {
      icon: '/app-icon-192.png',
      // The same notice twice (the push service was busy) stands there once.
      tag: push.tag,
      data: { url: pageOf(push.url) },
    }),
  );
});

self.addEventListener('notificationclick', (event) => {
  const { title, data } = event.notification;
  event.notification.close();
  event.waitUntil(
    self.clients.matchAll({ type: 'window', includeUncontrolled: true }).then(async (windows) => {
      // A window of the portal, not a file it has open. It is never moved from here: something can be half written there.
      const pages = windows.filter((w) => !new URL(w.url).pathname.startsWith('/api/'));
      const page = pages.find((w) => w.focused) || pages.find((w) => w.visibilityState === 'visible') || pages[0];
      if (!page) return self.clients.openWindow(data.url);
      page.postMessage({ type: 'push', title, url: data.url });
      return page.focus().catch(() => undefined); // the browser may not bring a window to the front
    }),
  );
});
