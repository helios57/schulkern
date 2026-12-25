// The service worker of Schulkern: it shows a push and leads to what the push is about (slice 8A.5), and it opens the app without a network from the files
// that a page has kept for a running alarm (slice 7B.9, features/safety/alarm-store.ts). It keeps nothing itself, holds no data of anybody, and never
// answers for the server: what is no page and no file of the app does not pass through it.
self.addEventListener('install', () => self.skipWaiting());
self.addEventListener('activate', (event) => event.waitUntil(self.clients.claim()));

/** The files that a page has kept (features/safety/alarm-store.ts). */
const APP = 'schulkern-app';
/** How long a page waits for a server that says nothing, while the app is here. */
const WAIT_MS = 4000;
/** What the server alone answers. */
const SERVER = /^\/(api|auth|ical|rpc|gallery|theme\.css|school\.json|logo\.png)(\/|$)/;
/** A file whose name changes with its content. */
const HASHED = /-[A-Za-z0-9_-]{8}\.(js|css|woff2)$/;

async function kept(path) {
  return (await caches.has(APP)) ? (await caches.open(APP)).match(path) : undefined;
}

/** The network first; what is kept when there is none, or when it says nothing for a while. */
async function inTime(request, path) {
  const index = await kept(path);
  if (!index) return fetch(request);
  let timer;
  const late = new Promise((resolve) => (timer = setTimeout(() => resolve(index), WAIT_MS)));
  try {
    return await Promise.race([fetch(request), late]);
  } catch {
    return index;
  } finally {
    clearTimeout(timer);
  }
}

self.addEventListener('fetch', (event) => {
  const { request } = event;
  const { origin, pathname, search } = new URL(request.url);
  if (request.method !== 'GET' || origin !== self.location.origin || SERVER.test(pathname)) return;
  if (request.mode === 'navigate') event.respondWith(inTime(request, '/'));
  // The files of the kept page, which do not wait for the network: the hashed ones, and the scripts it names itself (alarm-store.ts).
  else if (HASHED.test(pathname) || pathname === '/kept.js' || (pathname === '/boot.js' && search === '?kept'))
    event.respondWith(kept(pathname).then((file) => file || fetch(request)));
  else if (pathname === '/boot.js') event.respondWith(inTime(request, pathname));
});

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
