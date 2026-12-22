import { createDecipheriv, createECDH, hkdfSync, randomBytes, verify, createPublicKey } from 'node:crypto';
import { createServer } from 'node:http';
import type { AddressInfo } from 'node:net';
import type { Page } from '@playwright/test';

// A push service on this machine and a browser that subscribes to it (slice 8A.5; REQ-TECH-RPC-009). A browser of a test has no push service of
// its maker, so its `subscribe` hands out an address of this one. Everything else is real: the server encrypts and signs, this service checks
// both as a browser does, and the service worker of the page gets the text (Chrome DevTools Protocol) and shows it.

export interface Push {
  /** The device it is for, as the test named it. */
  device: string;
  text: string;
  /** The claims of the signature, which was checked with the key the browser subscribed with. */
  claims: { aud: string; sub: string; exp: number };
}

const b64 = (b: Uint8Array) => Buffer.from(b).toString('base64url');

export class PushService {
  readonly pushes: Push[] = [];
  private readonly devices = new Map<
    string,
    { ecdh: ReturnType<typeof createECDH>; auth: Buffer; serverKey: string }
  >();
  private readonly http = createServer((req, res) => {
    const parts: Buffer[] = [];
    req.on('data', (d: Buffer) => parts.push(d));
    req.on('end', () => {
      const name = decodeURIComponent(req.url!.slice(1));
      this.pushes.push(this.open(name, Buffer.concat(parts), req.headers.authorization ?? ''));
      res.writeHead(201).end();
    });
  });

  async start(): Promise<void> {
    await new Promise<void>((done) => this.http.listen(0, '127.0.0.1', done));
  }

  async stop(): Promise<void> {
    this.http.closeAllConnections();
    await new Promise<void>((done) => this.http.close(() => done()));
  }

  /** Gives the browser of the page this push service, under a name for the device. Call it before the page is opened. */
  async serve(page: Page, device: string): Promise<void> {
    const ecdh = createECDH('prime256v1');
    ecdh.generateKeys();
    const auth = randomBytes(16);
    const entry = { ecdh, auth, serverKey: '' };
    this.devices.set(device, entry);
    await page.exposeFunction('testPushSubscribed', (key: string) => {
      entry.serverKey = key;
    });
    await page.context().grantPermissions(['notifications']);
    const { port } = this.http.address() as AddressInfo;
    await page.addInitScript(
      (own) => {
        const bytes = (text: string) =>
          Uint8Array.from(atob(text.replace(/-/g, '+').replace(/_/g, '/')), (c) => c.charCodeAt(0)).buffer;
        // A browser without a screen refuses every hint; the person of the test says yes.
        Object.defineProperty(Notification, 'permission', { get: () => 'granted' });
        Notification.requestPermission = () => Promise.resolve('granted');
        // As in a browser, the subscription outlives the page.
        const held = 'test.push';
        const subscription = {
          endpoint: own.endpoint,
          getKey: (name: string) => bytes(name === 'auth' ? own.auth : own.p256dh),
          unsubscribe: () => {
            localStorage.removeItem(held);
            return Promise.resolve(true);
          },
        } as unknown as PushSubscription;
        PushManager.prototype.getSubscription = () =>
          Promise.resolve(localStorage.getItem(held) === null ? null : subscription);
        PushManager.prototype.subscribe = async (options) => {
          const key = new Uint8Array(options!.applicationServerKey as ArrayBuffer);
          await (window as unknown as { testPushSubscribed: (key: string) => Promise<void> }).testPushSubscribed(
            btoa(String.fromCharCode(...key)),
          );
          localStorage.setItem(held, 'yes');
          return subscription;
        };
      },
      {
        endpoint: `http://127.0.0.1:${port}/${encodeURIComponent(device)}`,
        auth: b64(auth),
        p256dh: b64(ecdh.getPublicKey()),
      },
    );
  }

  /** Reads a push as the browser does (RFC 8291) and checks its signature (RFC 8292). */
  private open(device: string, body: Buffer, authorization: string): Push {
    const { ecdh, auth, serverKey } = this.devices.get(device)!;
    const [salt, sender, sealed] = [body.subarray(0, 16), body.subarray(21, 86), body.subarray(86)];
    const derive = (secret: Uint8Array, s: Uint8Array, info: Uint8Array | string, n: number) =>
      Buffer.from(hkdfSync('sha256', secret, s, info, n));
    const info = Buffer.concat([Buffer.from('WebPush: info\0'), ecdh.getPublicKey(), sender]);
    const shared = derive(ecdh.computeSecret(sender), auth, info, 32);
    const plain = createDecipheriv(
      'aes-128-gcm',
      derive(shared, salt, 'Content-Encoding: aes128gcm\0', 16),
      derive(shared, salt, 'Content-Encoding: nonce\0', 12),
    );
    plain.setAuthTag(sealed.subarray(-16));
    const text = Buffer.concat([plain.update(sealed.subarray(0, -16)), plain.final()]).subarray(0, -1);

    const [, signed, signature, k] = /^vapid t=([\w-]+\.[\w-]+)\.([\w-]+), k=([\w-]+)$/.exec(authorization)!;
    const point = Buffer.from(k!, 'base64url');
    if (!point.equals(Buffer.from(serverKey, 'base64')))
      throw new Error('signed with another key than the browser has');
    const publicKey = createPublicKey({
      format: 'jwk',
      key: { kty: 'EC', crv: 'P-256', x: b64(point.subarray(1, 33)), y: b64(point.subarray(33)) },
    });
    const good = verify(
      'sha256',
      Buffer.from(signed!),
      { key: publicKey, dsaEncoding: 'ieee-p1363' },
      Buffer.from(signature!, 'base64url'),
    );
    if (!good) throw new Error('the signature does not hold');
    const claims = JSON.parse(Buffer.from(signed!.split('.')[1]!, 'base64url').toString()) as Push['claims'];
    return { device, text: text.toString(), claims };
  }
}

/** What a push shows: its title, the page a tap on it leads to, and the notice it is about. */
export interface Hint {
  title: string;
  url: string;
  tag: string;
}

type Worker = {
  shown: Hint[];
  opened: string[];
  registration: ServiceWorkerRegistration;
  clients: object;
  dispatchEvent(event: Event): boolean;
};

/**
 * Hands a push to the service worker of the page's browser, as the browser does when one arrives, and returns how to read what the worker
 * shows then. A browser without a screen shows no hint, so the worker's request to show one is written down instead.
 */
export async function deliver(page: Page, text: string): Promise<() => Promise<Hint[]>> {
  const context = page.context();
  const worker = context.serviceWorkers()[0] ?? (await context.waitForEvent('serviceworker'));
  await worker.evaluate(() => {
    const self = globalThis as unknown as Worker;
    self.shown = [];
    self.registration.showNotification = (title, options) => {
      self.shown.push({ title, url: (options!.data as Hint).url, tag: options!.tag! });
      return Promise.resolve();
    };
  });
  const cdp = await context.newCDPSession(page);
  const registered = new Promise<string>((done) =>
    cdp.on('ServiceWorker.workerRegistrationUpdated', ({ registrations }) => {
      if (registrations[0]) done(registrations[0].registrationId);
    }),
  );
  await cdp.send('ServiceWorker.enable');
  await cdp.send('ServiceWorker.deliverPushMessage', {
    origin: new URL(page.url()).origin,
    registrationId: await registered,
    data: text,
  });
  await cdp.detach();
  return () => worker.evaluate(() => (globalThis as unknown as Worker).shown);
}

/**
 * Taps the hint that `deliver` has shown: the worker gets the event the browser would send. With `closed` no window of the portal is open; it
 * returns the pages the worker opens then.
 */
export async function tap(page: Page, closed = false): Promise<string[]> {
  return page
    .context()
    .serviceWorkers()[0]!
    .evaluate(async (none) => {
      const self = globalThis as unknown as Worker;
      const { title, url } = self.shown.at(-1)!;
      self.opened = [];
      const clients = self.clients as {
        matchAll: () => Promise<unknown[]>;
        openWindow: (url: string) => Promise<void>;
      };
      const matchAll = clients.matchAll;
      if (none) clients.matchAll = () => Promise.resolve([]);
      clients.openWindow = (page) => {
        self.opened.push(page);
        return Promise.resolve();
      };
      let done: Promise<unknown> = Promise.resolve();
      const event = Object.defineProperties(new Event('notificationclick'), {
        notification: { value: { title, data: { url }, close: () => undefined } },
        waitUntil: { value: (work: Promise<unknown>) => (done = work) },
      });
      self.dispatchEvent(event);
      await done;
      clients.matchAll = matchAll;
      return self.opened;
    }, closed);
}

/** Whether the browser of the page holds a subscription. */
export const holdsSubscription = (page: Page): Promise<boolean> =>
  page.evaluate(() => localStorage.getItem('test.push') !== null);
