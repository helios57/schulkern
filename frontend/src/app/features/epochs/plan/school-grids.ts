import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { SettingsServiceDefinition } from '../../../../gen/schulkern/core/v1/settings';
import { EventStream } from '../../../core/rpc/events';
import { SETTINGS_CHANGED } from '../../../core/rpc/session.store';

/**
 * Whether the school has two time grids or more (slice 2D.10): then the pages that draw a student's week name her
 * grid. The settings are readable by every role; a failed read leaves it false (no caption).
 */
@Injectable()
export class SchoolGrids {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  readonly many = signal(false);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const subs = [
      events?.of(SETTINGS_CHANGED).subscribe(() => void this.load()),
      events?.snapshots.subscribe(() => void this.load()),
    ];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
    void this.load();
  }

  private async load(): Promise<void> {
    try {
      const service = SettingsServiceDefinition;
      const answer = await firstValueFrom(this.transport.request(service, service.methods.getSchoolSettings, {}));
      this.many.set((answer.settings?.timeGrids.length ?? 0) > 1);
    } catch (error) {
      console.warn('the time grids did not load', error);
    }
  }
}
