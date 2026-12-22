import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { CatalogServiceDefinition, CoachingSettings } from '../../../../gen/schulkern/epochs/v1/catalog';
import { EventStream } from '../../../core/rpc/events';
import { SETTINGS_CHANGED } from '../../../core/rpc/session.store';

/** The live event of a change of the coaching settings of a grid (scope school; slice 2F.9c). */
const COACHING_EVENT = 'schulkern.epochs.v1.CoachingSettingsChanged';

/**
 * The coaching settings of the time grids (slice 2F.9c; REQ-CUST-ACAD-054): every role reads them, the school admin saves
 * them. `changes` moves with a change of the settings of a grid (another window of the admin), a change of the school
 * settings (a window may have gone) and a reload the stream asks for.
 */
@Injectable()
export class CoachingApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = CatalogServiceDefinition;
  readonly changes = signal(0);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [
      events?.of(COACHING_EVENT).subscribe(bump),
      events?.of(SETTINGS_CHANGED).subscribe(bump),
      events?.snapshots.subscribe(bump),
    ];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }

  /** The settings of one grid. */
  async load(gridId: string): Promise<CoachingSettings | undefined> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.listCoachingSettings, { gridId }),
    );
    return answer.settings[0];
  }

  /** Saves the settings of a grid (`opened` are those the form was opened with); the settings after the save and when the server saved them. */
  async save(
    idempotencyKey: string,
    settings: CoachingSettings,
    opened: CoachingSettings | undefined,
  ): Promise<{ stored: CoachingSettings | undefined; savedAt: Date | undefined }> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.saveCoachingSettings, {
        idempotencyKey,
        settings,
        opened,
      }),
    );
    return { stored: answer.settings, savedAt: answer.savedAt };
  }
}
