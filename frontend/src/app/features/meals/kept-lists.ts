import { Injectable, inject, signal } from '@angular/core';
import { GetKitchenDayResponse } from '../../../gen/schulkern/meals/v1/meals';
import { deviceNow } from '../../core/browser-clock';
import { zurichTime } from '../../core/format/zurich-time';
import { OfflineVault, Safe } from '../../core/offline-vault/offline-vault';

const SAFE = 'kitchen';

/** A list as it was read, and when, by the clock of the device. */
export interface KeptList {
  readonly list: GetKitchenDayResponse;
  readonly at: string;
}

/**
 * The lists of the kitchen for a time without a network, in the offline vault: every day that was looked at, until midnight. They live as long as the
 * page of the app does, so the way to *Darstellung* and back does not lose them (UJ-11.E51).
 */
@Injectable({ providedIn: 'root' })
export class KeptLists {
  private readonly vault = inject(OfflineVault);
  private readonly safe = signal<Safe | undefined>(undefined);

  /** Whether any list is held: at midnight all of them go, also from the screen. */
  held(): boolean {
    return this.safe()?.listed() ?? false;
  }

  async keep(name: string, list: GetKitchenDayResponse): Promise<string> {
    const now = deviceNow();
    const midnight = deviceNow().setHours(24, 0, 0, 0);
    const at = zurichTime(now.toISOString());
    const safe = await this.vault.open(SAFE, midnight - now.getTime());
    await Promise.all([
      safe.put(name, GetKitchenDayResponse.encode(list).finish()),
      safe.put(`${name} at`, new TextEncoder().encode(at)),
    ]);
    this.safe.set(safe);
    return at;
  }

  async find(name: string): Promise<KeptList | undefined> {
    // It is there already or it is empty: nothing is prolonged.
    const safe = await this.vault.open(SAFE, 0);
    this.safe.set(safe);
    const [list, at] = await Promise.all([safe.get(name), safe.get(`${name} at`)]);
    return list && at ? { list: GetKitchenDayResponse.decode(list), at: new TextDecoder().decode(at) } : undefined;
  }
}
