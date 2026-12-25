import { Injectable, inject, signal } from '@angular/core';
import { ALARM_DB, alarmOwner, dropAlarm, markAlarm } from '../../core/alarm-mark';
import { deviceNow } from '../../core/browser-clock';
import { I18n } from '../../core/i18n/i18n';
import { PageOwner } from '../../core/page-owner';
import { SessionEnd } from '../../core/session-end';

/** How long the list of an alarm stays on the device after its last tick. */
export const KEPT_MS = 12 * 60 * 60 * 1000;
/** The files of the app that open the list without a network (public/push-worker.js answers with them). */
export const APP_CACHE = 'schulkern-app';

/** What an earlier page has left. */
export interface KeptAlarm {
  /** The lists by the ID of their alarm; none once their time is over. */
  readonly lists: readonly { id: string; value: Uint8Array }[];
  /** What waits, in the order in which it was done. */
  readonly steps: readonly { id: string; value: Uint8Array }[];
  /** How long the lists may still stay, in milliseconds; 0 without one. */
  readonly leftMs: number;
}

interface Sealed {
  iv: Uint8Array<ArrayBuffer>;
  data: ArrayBuffer;
}

const NOTHING: KeptAlarm = { lists: [], steps: [], leftMs: 0 };

/**
 * What of a running alarm outlives the page (ADR-13 *One exception, the running alarm*; REQ-CUST-SAFE-008, REQ-TECH-SEC-007; UJ-09.S90): the lists and the
 * ticks that wait, below the offline vault, because a phone that sleeps drops the page. Every value is sealed with a key that no script can read and
 * that lies beside it: that keeps the names out of a plain look at the files, not from somebody who copies the profile of the browser. Whoever writes
 * here leaves out what the ADR forbids (features/safety/alarm-kept.ts). It ends with the alarm, 12 hours after the last tick, at the sign-out and before
 * another account sees anything (core/alarm-mark.ts); ticks that wait outlive the list. Where the browser has no such store, the memory is all there is.
 */
@Injectable({ providedIn: 'root' })
export class AlarmStore {
  private readonly owner = inject(PageOwner);
  private readonly sessionEnd = inject(SessionEnd);
  private readonly i18n = inject(I18n);
  private open: Promise<IDBDatabase> | undefined;
  private last: Promise<unknown> = Promise.resolve();
  private readonly written = signal(true);
  /** How many writes wait their turn: while one does, nothing of the store goes. */
  private writes = 0;
  /** The page was opened from the kept files (public/kept.js), or has kept them. */
  private readonly app = signal(document.documentElement.hasAttribute('data-kept'));

  /** What waits here outlives the page, and the app opens again without a network: closing it loses nothing. */
  readonly safe = () => this.app() && this.written();

  /** What an earlier page of the same person has left; nothing for somebody else. */
  read(): Promise<KeptAlarm> {
    if (!this.owner.account || alarmOwner() !== this.owner.account) return Promise.resolve(NOTHING);
    return this.queued(async (db) => {
      const seal = await this.key(db);
      const at = (await ask(db.transaction('meta').objectStore('meta').get('last'))) as number | undefined;
      const now = deviceNow().getTime();
      // Setting the clock back prolongs nothing.
      const leftMs = at === undefined || now < at ? 0 : Math.max(0, at + KEPT_MS - now);
      if (leftMs === 0) await this.clearLists(db);
      const all = async (store: 'lists' | 'steps') => {
        const rows = (await ask(db.transaction(store).objectStore(store).getAll())) as { id: string; sealed: Sealed }[];
        return Promise.all(rows.map(async ({ id, sealed }) => ({ id, value: await this.unseal(seal, sealed) })));
      };
      return { lists: await all('lists'), steps: await all('steps'), leftMs };
    }, NOTHING);
  }

  /**
   * Keeps the list of an alarm instead of the one before. signAt: when the last start or tick on it was, by the clock of the device; undefined when the list
   * does not say it. Reading a list prolongs nothing.
   */
  putList(id: string, value: Uint8Array, signAt: number | undefined): Promise<void> {
    return this.write('lists', id, value, signAt);
  }

  /** Keeps something she did until the server has it. */
  addStep(id: string, value: Uint8Array): Promise<void> {
    return this.write('steps', id, value, deviceNow().getTime());
  }

  removeSteps(ids: readonly string[]): Promise<void> {
    return this.remove('steps', ids);
  }

  /** The alarm is over. With the last one goes the key too. */
  dropList(id: string): Promise<void> {
    return this.remove('lists', [id]);
  }

  /** The session has ended: no list stays, what waits does. */
  dropLists(): Promise<void> {
    if (!alarmOwner()) return Promise.resolve();
    return this.queued((db) => this.clearLists(db).then(() => this.tidy(db)), undefined);
  }

  private async write(
    store: 'lists' | 'steps',
    id: string,
    value: Uint8Array,
    signAt: number | undefined,
  ): Promise<void> {
    if (this.sessionEnd.ended || !this.owner.account) return;
    const { account } = this.owner;
    // The store of before is dropped, or going: this one begins a new one behind it.
    if (alarmOwner() !== account) this.last = this.last.then(() => this.close());
    dropAlarm(account);
    markAlarm(account);
    this.writes++;
    this.last = this.last.then(() => void this.writes--);
    this.written.set(
      await this.queued(async (db) => {
        const iv = crypto.getRandomValues(new Uint8Array(12));
        const params = { name: 'AES-GCM', iv, additionalData: this.bound() };
        const data = await crypto.subtle.encrypt(params, await this.key(db), value.slice());
        if (this.sessionEnd.ended || alarmOwner() !== account) return false;
        const t = db.transaction([store, 'meta'], 'readwrite');
        const rows = t.objectStore(store);
        const old = await ask(rows.index('id').getKey(id));
        if (old !== undefined) rows.delete(old);
        rows.add({ id, sealed: { iv, data } });
        const meta = t.objectStore('meta');
        const now = deviceNow().getTime();
        const last = (await ask(meta.get('last'))) as number | undefined;
        const at = Math.min(signAt ?? last ?? now, now);
        // One that lies ahead is of a clock that was set back since.
        if (last === undefined || last > now || at > last) meta.put(at, 'last');
        await done(t);
        return true;
      }, false),
    );
  }

  private remove(store: 'lists' | 'steps', ids: readonly string[]): Promise<void> {
    if (!alarmOwner()) return Promise.resolve();
    return this.queued(async (db) => {
      const t = db.transaction(store, 'readwrite');
      const rows = t.objectStore(store);
      for (const id of ids) {
        const key = await ask(rows.index('id').getKey(id));
        if (key !== undefined) rows.delete(key);
      }
      await done(t);
      await this.tidy(db);
    }, undefined);
  }

  private async clearLists(db: IDBDatabase): Promise<void> {
    const t = db.transaction('lists', 'readwrite');
    t.objectStore('lists').clear();
    await done(t);
  }

  /** Nothing is left: the whole store goes, its key and the mark. */
  private async tidy(db: IDBDatabase): Promise<void> {
    const t = db.transaction(['lists', 'steps']);
    const left = await Promise.all([ask(t.objectStore('lists').count()), ask(t.objectStore('steps').count())]);
    if (left[0] + left[1] === 0 && this.writes === 0) dropAlarm();
  }

  private bound(): Uint8Array<ArrayBuffer> {
    return new TextEncoder().encode(this.owner.account);
  }

  /** The key of the store, made with it; it cannot be read out by a script. */
  private async key(db: IDBDatabase): Promise<CryptoKey> {
    const known = (await ask(db.transaction('meta').objectStore('meta').get('key'))) as CryptoKey | undefined;
    if (known) return known;
    const made = await crypto.subtle.generateKey({ name: 'AES-GCM', length: 256 }, false, ['encrypt', 'decrypt']);
    const t = db.transaction('meta', 'readwrite');
    t.objectStore('meta').put(made, 'key');
    await done(t);
    return made;
  }

  private async unseal(key: CryptoKey, { iv, data }: Sealed): Promise<Uint8Array> {
    const params = { name: 'AES-GCM', iv, additionalData: this.bound() };
    return new Uint8Array(await crypto.subtle.decrypt(params, key, data));
  }

  /** One after the other, in the order of the calls: a start stands before the ticks in it. */
  private queued<T>(work: (db: IDBDatabase) => Promise<T>, without: T): Promise<T> {
    const { account } = this.owner;
    const run = this.last.then(async () => {
      try {
        // She may have signed out while this waited: nothing of hers is written then, and no store begins anew.
        if (this.sessionEnd.ended || alarmOwner() !== account) return without;
        return await work(await this.db());
      } catch (error) {
        console.warn('the alarm is only in the memory of this page', error);
        return without;
      }
    });
    this.last = run;
    return run;
  }

  private async close(): Promise<void> {
    const db = await this.open?.catch(() => undefined);
    db?.close();
    this.open = undefined;
  }

  private db(): Promise<IDBDatabase> {
    this.open ??= new Promise<IDBDatabase>((resolve, reject) => {
      const request = indexedDB.open(ALARM_DB, 1);
      request.onupgradeneeded = () => {
        const db = request.result;
        db.createObjectStore('meta');
        for (const name of ['lists', 'steps'])
          db.createObjectStore(name, { autoIncrement: true }).createIndex('id', 'id', { unique: true });
      };
      request.onsuccess = () => {
        const db = request.result;
        // It is dropped, here or in another tab: the next call opens a new one.
        db.onversionchange = () => {
          db.close();
          this.open = undefined;
        };
        resolve(db);
      };
      request.onerror = () => {
        this.open = undefined;
        reject(request.error!);
      };
    });
    return this.open;
  }

  private keeping: Promise<void> | undefined;

  /** Keeps the files that open the list without a network, once a page: public code, the same for everyone. */
  keepApp(): Promise<void> {
    this.keeping ??= this.cacheApp().then(
      () => this.app.set(true),
      (error: unknown) => {
        console.warn('the app will not open without a network', error);
        this.keeping = undefined;
      },
    );
    return this.keeping;
  }

  private async cacheApp(): Promise<void> {
    await navigator.serviceWorker.register('/push-worker.js', { updateViaCache: 'none' });
    const index = await this.owner.fetch('/', { cache: 'no-cache' });
    const html = await index.clone().text();
    const page = new DOMParser().parseFromString(html, 'text/html');
    const named = [...page.querySelectorAll('script[src], link[rel=stylesheet], link[rel=modulepreload]')]
      .map((e) => `/${(e.getAttribute('src') ?? e.getAttribute('href'))!.replace(/^\//, '')}`)
      .filter((path) => path !== '/theme.css');
    const own = document.querySelector('script[type="module"][src]')?.getAttribute('src');
    // A new version is out: its files are kept by the page that it opens.
    if (!own || !html.includes(own)) throw new Error('another version is out');
    const files = (window as { skFilesOf?: (start: string, locale: string) => string[] }).skFilesOf;
    if (!files) throw new Error('the build has no lists');
    const all = new Set(['/kept.js', ...named, ...files('standby', this.i18n.locale()).map((f) => `/${f}`)]);
    const cache = await caches.open(APP_CACHE);
    await Promise.all(
      [...all].map(async (path) =>
        (await cache.match(path)) && !/^\/(boot|kept)\.js$/.test(path) ? undefined : cache.add(path),
      ),
    );
    await cache.put('/', keptIndex(html, index.headers));
    for (const old of await cache.keys()) {
      const { pathname } = new URL(old.url);
      if (pathname !== '/' && !all.has(pathname)) await cache.delete(old);
    }
  }
}

/**
 * The page as it opens without a server: marked as kept, with its own first script (public/kept.js), the boot.js it was kept with, and without the theme of
 * the school, for which the first paint would wait.
 */
function keptIndex(html: string, headers: Headers): Response {
  const page = html
    .replace('<html ', '<html data-kept ')
    .replace(/<link rel="stylesheet" href="theme\.css"[^>]*>/, '')
    .replace('<script src="boot.js">', '<script src="kept.js"></script><script src="boot.js?kept">');
  return new Response(page, {
    headers: { 'Content-Type': headers.get('Content-Type') ?? 'text/html; charset=utf-8', ...csp(headers) },
  });
}

/** The kept page has the policy it came with. */
const csp = (headers: Headers): Record<string, string> => {
  const policy = headers.get('Content-Security-Policy');
  return policy ? { 'Content-Security-Policy': policy } : {};
};

function ask<T>(request: IDBRequest<T>): Promise<T> {
  return new Promise((resolve, reject) => {
    request.onsuccess = () => resolve(request.result);
    request.onerror = () => reject(request.error!);
  });
}

function done(t: IDBTransaction): Promise<void> {
  return new Promise((resolve, reject) => {
    t.oncomplete = () => resolve();
    t.onerror = t.onabort = () => reject(t.error ?? new Error('aborted'));
  });
}
