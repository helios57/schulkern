import { Injectable, effect, inject, signal, untracked } from '@angular/core';
import { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { GetKitchenDayResponse } from '../../../gen/schulkern/meals/v1/meals';
import { deviceNow } from '../../core/browser-clock';
import { zurichTime } from '../../core/format/zurich-time';
import { OfflineVault, Safe } from '../../core/offline-vault/offline-vault';
import { numericDate } from '../../core/people/labels';
import { MealsApi } from './meals.api';

const SAFE = 'kitchen';
/** Where the safe holds which day is today, as the server said it last. */
const TODAY = 'today';
const NOTHING = new Uint8Array();

/** A list as it was read, and when, by the clock of the device. */
export interface KeptList {
  readonly list: GetKitchenDayResponse;
  readonly at: string;
}

interface Read {
  readonly day: LocalDate;
  readonly site: string;
}

const nameOf = (day: string, site: string): string => `${day} ${site}`;

/**
 * The lists of the kitchen for a time without a network, in the offline vault, until midnight. They live as long as the page of the app does, so the
 * way to *Darstellung* and back does not lose them (UJ-11.E51).
 *
 * There is one copy of a day at a site, however it was asked for; *Heute* only says which day that is. So an older copy never stands in for a newer
 * one. When something changes, every copy but the one read last goes at once (a consent that was withdrawn must not leave its tag on another day), and
 * today's is read again. The page reads its own list again itself while it is open.
 */
@Injectable()
export class KeptLists {
  private readonly vault = inject(OfflineVault);
  private readonly api = inject(MealsApi);
  private readonly safe = signal<Safe | undefined>(undefined);
  /** The names of the copies. */
  private readonly names = new Set<string>();
  private last: Read | undefined;
  private today: LocalDate | undefined;
  private changes = 0;
  /** The page of the kitchen is on the screen. */
  open = false;

  constructor() {
    let seen = untracked(this.api.changes);
    effect(() => {
      const now = this.api.changes();
      if (now === seen) return;
      seen = now;
      untracked(() => void this.changed());
    });
  }

  /** Whether any list is held: at midnight all of them go, also from the screen. */
  held(): boolean {
    return this.safe()?.listed() ?? false;
  }

  /** Keeps an answer of the server; tells when it was read. */
  async keep(list: GetKitchenDayResponse, site: string): Promise<string> {
    this.last = { day: list.day!, site };
    return this.put(list, site);
  }

  /** The list of a day, or of today without one. */
  async find(day: LocalDate | undefined, site: string): Promise<KeptList | undefined> {
    // It is there already or it is empty: nothing is prolonged.
    const safe = await this.vault.open(SAFE, 0);
    this.safe.set(safe);
    const text = async (name: string) => new TextDecoder().decode((await safe.get(name)) ?? NOTHING);
    const name = nameOf(day ? numericDate(day) : await text(TODAY), site);
    const [list, at] = await Promise.all([safe.get(name), text(`${name} at`)]);
    return list?.length ? { list: GetKitchenDayResponse.decode(list), at } : undefined;
  }

  private async put(list: GetKitchenDayResponse, site: string): Promise<string> {
    const now = deviceNow();
    const midnight = deviceNow().setHours(24, 0, 0, 0);
    const at = zurichTime(now.toISOString());
    const name = nameOf(numericDate(list.day), site);
    this.names.add(name);
    this.today = list.currentDay;
    const safe = await this.vault.open(SAFE, midnight - now.getTime());
    const text = new TextEncoder();
    await Promise.all([
      safe.put(name, GetKitchenDayResponse.encode(list).finish()),
      safe.put(`${name} at`, text.encode(at)),
      safe.put(TODAY, text.encode(numericDate(list.currentDay))),
    ]);
    this.safe.set(safe);
    return at;
  }

  private async changed(): Promise<void> {
    const round = ++this.changes;
    const { last, today } = this;
    if (!last) return;
    const stays = nameOf(numericDate(last.day), last.site);
    const gone = [...this.names].filter((name) => name !== stays);
    gone.forEach((name) => this.names.delete(name));
    const safe = await this.vault.open(SAFE, 0);
    await Promise.all(gone.map((name) => safe.put(name, NOTHING)));
    const again: Read[] = this.open ? [] : [last];
    if (today && numericDate(today) !== numericDate(last.day)) again.push({ day: today, site: last.site });
    for (const { day, site } of again) {
      try {
        const list = await this.api.kitchen(day, site);
        // A later change reads again itself.
        if (round !== this.changes) return;
        await this.put(list, site);
      } catch {
        // The connection went: what is missing says so, and the list read last says from when it is.
        return;
      }
    }
  }
}
