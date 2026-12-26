import { DOCUMENT, DestroyRef, Injectable, Signal, WritableSignal, computed, inject, signal } from '@angular/core';
import { deviceNow } from '../browser-clock';
import { PageOwner } from '../page-owner';
import { EndReason, SessionEnd } from '../session-end';
import { LossSheet } from '../shell/loss.sheet';

/** Something a person entered that the school does not have yet: a tick. The same id counts once. */
export interface Entry {
  /** A UUID, by which the server takes it once too. */
  id: string;
  value: Uint8Array;
}

/**
 * What a page keeps for a time without a network. It has two parts that end apart: the list (who rides, who belongs to the alarm, with the
 * numbers to call), which the server can give again, and the entries that wait, which exist nowhere else until they are sent. Every value is a
 * protobuf message of the feature. The calls to a safe happen in the order in which they were made.
 */
export interface Safe {
  /** False once the list has ended: it belongs off the screen then. */
  readonly listed: Signal<boolean>;
  /** Stores a value of the list, instead of the one before. False when the list has ended: nothing was stored. */
  put(name: string, value: Uint8Array): Promise<boolean>;
  /** A value of the list; undefined for none, and for every one of them once the list has ended. */
  get(name: string): Promise<Uint8Array | undefined>;
  /** Stores one entry. False when the safe is gone (she signed out, or it was destroyed): nothing was stored. */
  add(entry: Entry): Promise<boolean>;
  /** The server has confirmed exactly these. An entry that was made while they were on their way stays. */
  remove(ids: readonly string[]): Promise<void>;
  /** The entries that wait, in the order in which they were added. */
  waiting(): Promise<readonly Entry[]>;
}

interface Held {
  readonly owner: string;
  readonly list: Map<string, Uint8Array>;
  readonly waiting: Map<string, Uint8Array>;
  readonly listed: WritableSignal<boolean>;
  /** When the list ends: by the time that has passed, and by the clock of the device; undefined once it has ended. */
  ends: { elapsed: number; clock: number } | undefined;
  check: ReturnType<typeof setTimeout> | undefined;
  /** The call that was made last; the next one comes after it. */
  last: Promise<unknown>;
}

/** How often a list asks whether its time is over: a device that slept notices it soon after it wakes. */
export const CHECK_MS = 15_000;

/**
 * The offline vault (REQ-TECH-RPC-010, REQ-TECH-SEC-007, ADR-13), one for the page: the trip of the school bus, the list of an alarm, the list of
 * the kitchen. Everything lives in the memory of this page. A closed or reloaded page has lost it, so the page of the feature says that it has to
 * stay open (*Lass diese Seite offen*) and how many entries wait, and a browser that can asks before it closes. The one exception is the running
 * alarm, which has a store of its own below it (keptBelow, features/safety/alarm-store.ts).
 *
 * What ends what:
 * - The list ends after the time it was opened for: by the time that has passed or by the clock of the device, whichever comes first. Many devices
 *   do not count the time in which they sleep, and a clock can be set; setting it back prolongs nothing. Opening the safe again with a later end
 *   prolongs the list. What waits outlives it: it goes when it is sent, when the feature gives it up (destroy), or when the person leaves.
 * - Signing out and another person's page wipe everything at once, before any request, and ask first when entries wait (SessionEnd, PageOwner).
 * - A session that the server ended (1008: a changed role, a lock; the short session on a shared tablet) wipes the lists. What waits stays for the
 *   same person, who may sign in again on this page.
 * - After either, no late answer opens or fills a safe until somebody has signed in.
 * - A right that ends while the page is open (the trip runs on another device, a new pickup restriction, no longer on duty) is known to the feature
 *   alone: it drops its list (dropList), or stores the one that the server gives now. Nobody else does it for the feature.
 */
@Injectable({ providedIn: 'root' })
export class OfflineVault {
  private readonly pageOwner = inject(PageOwner);
  private readonly sessionEnd = inject(SessionEnd);
  private readonly safes = new Map<string, Held>();
  private readonly counted = signal(0);

  /** How many entries wait, over all safes. */
  readonly waiting = this.counted.asReadonly();
  private readonly below = new Map<string, () => boolean>();
  /** Whether closing the page would lose something. */
  readonly unsent = computed(
    () => this.counted() > 0 && [...this.safes].some(([id, held]) => held.waiting.size > 0 && !this.below.get(id)?.()),
  );

  constructor() {
    this.sessionEnd.keep(
      { waiting: () => this.counted(), end: async (reason) => this.sessionEnded(reason) },
      LossSheet,
    );
    const document = inject(DOCUMENT);
    // iOS never asks: there the words of the page are all there is.
    const closing = (event: Event) => {
      if (this.unsent()) event.preventDefault();
    };
    // The page is on the screen again, perhaps after hours.
    const back = () => {
      for (const held of this.safes.values()) this.listed(held);
    };
    const view = document.defaultView!;
    view.addEventListener('beforeunload', closing);
    document.addEventListener('visibilitychange', back);
    inject(DestroyRef).onDestroy(() => {
      view.removeEventListener('beforeunload', closing);
      document.removeEventListener('visibilitychange', back);
      for (const held of this.safes.values()) clearTimeout(held.check);
    });
  }

  /** What waits in this safe outlives the page while `kept` says so: a store of the feature lies below it (the running alarm, ADR-13). */
  keptBelow(id: string, kept: () => boolean): void {
    this.below.set(id, kept);
  }

  /** Whether there is a safe with this id: its list has not ended, or something waits. */
  async has(id: string): Promise<boolean> {
    return this.mine(id) !== undefined;
  }

  /** The ids of the safes that begin like this. */
  async ids(prefix: string): Promise<string[]> {
    return [...this.safes.keys()].filter((id) => id.startsWith(prefix) && this.mine(id));
  }

  /**
   * The safe with this id; a new one when there is none. Its list ends after lastsMs (by the clock of the server: the end of the day less its now);
   * a list that has not ended goes on until the later of the two. Works without a call to the server.
   */
  async open(id: string, lastsMs: number): Promise<Safe> {
    let held = this.safes.get(id);
    if (held && held.owner !== this.pageOwner.account) {
      this.drop(id, held);
      held = undefined;
    }
    if (!held) {
      held = {
        owner: this.pageOwner.account,
        list: new Map(),
        waiting: new Map(),
        listed: signal(false),
        ends: undefined,
        check: undefined,
        last: Promise.resolve(),
      };
      if (!this.sessionEnd.ended) this.safes.set(id, held);
    }
    if (!this.sessionEnd.ended) this.prolong(held, lastsMs);
    return this.safe(id, held);
  }

  /** Ends the list alone: a right is gone, or another device goes on. What waits stays. */
  async dropList(id: string): Promise<void> {
    const held = this.mine(id);
    if (held) this.endList(held);
  }

  /** Destroys a safe with what waits: everything is sent, or the person gives it up. */
  async destroy(id: string): Promise<void> {
    const held = this.safes.get(id);
    if (held) this.drop(id, held);
  }

  /** The safe, if it holds something and belongs to whoever this page belongs to. */
  private mine(id: string): Held | undefined {
    const held = this.safes.get(id);
    return held?.owner === this.pageOwner.account && (this.listed(held) || held.waiting.size > 0) ? held : undefined;
  }

  private safe(id: string, held: Held): Safe {
    // A safe that is gone takes nothing any more, also not a call that was on its way.
    const there = () => this.safes.get(id) === held;
    const queued = <T>(work: () => T): Promise<T> => {
      const done = held.last.then(work);
      held.last = done.catch(() => undefined);
      return done;
    };
    return {
      listed: held.listed.asReadonly(),
      put: (name, value) =>
        queued(() => {
          if (!there() || !this.listed(held)) return false;
          held.list.set(name, value.slice());
          return true;
        }),
      get: (name) => queued(() => (there() && this.listed(held) ? held.list.get(name)?.slice() : undefined)),
      add: (entry) =>
        queued(() => {
          if (!there() || this.sessionEnd.ended) return false;
          if (!held.waiting.has(entry.id)) held.waiting.set(entry.id, entry.value.slice());
          this.count();
          return true;
        }),
      remove: (ids) =>
        queued(() => {
          if (!there()) return;
          for (const entry of ids) held.waiting.delete(entry);
          this.count();
        }),
      waiting: () =>
        queued(() => (there() ? [...held.waiting].map(([entry, value]) => ({ id: entry, value: value.slice() })) : [])),
    };
  }

  /** Whether the list has not ended; it ends here when its time is over. */
  private listed(held: Held): boolean {
    const { ends } = held;
    if (ends && (performance.now() >= ends.elapsed || deviceNow().getTime() >= ends.clock)) this.endList(held);
    return held.ends !== undefined;
  }

  private prolong(held: Held, lastsMs: number): void {
    const elapsed = performance.now() + lastsMs;
    if (lastsMs <= 0 || (this.listed(held) && elapsed <= held.ends!.elapsed)) return;
    held.ends = { elapsed, clock: deviceNow().getTime() + lastsMs };
    held.listed.set(true);
    this.watch(held);
  }

  private watch(held: Held): void {
    clearTimeout(held.check);
    const left = held.ends!.elapsed - performance.now();
    held.check = setTimeout(
      () => {
        if (this.listed(held)) this.watch(held);
      },
      Math.max(Math.min(left, CHECK_MS), 0),
    );
  }

  private endList(held: Held): void {
    clearTimeout(held.check);
    held.ends = undefined;
    held.list.clear();
    held.listed.set(false);
  }

  private drop(id: string, held: Held): void {
    this.endList(held);
    held.waiting.clear();
    this.safes.delete(id);
    this.count();
  }

  private count(): void {
    this.counted.set([...this.safes.values()].reduce((sum, held) => sum + held.waiting.size, 0));
  }

  private sessionEnded(reason: EndReason): void {
    for (const [id, held] of [...this.safes]) {
      if (reason === 'left') this.drop(id, held);
      else this.endList(held);
    }
  }
}
