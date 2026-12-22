import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { CatalogServiceDefinition, LevelBand, LevelBands } from '../../../../gen/schulkern/epochs/v1/catalog';
import { EventStream } from '../../../core/rpc/events';
import { SETTINGS_CHANGED } from '../../../core/rpc/session.store';

/** The live event of a change of the bands of a level (scope school; slice 2D.25). */
const BANDS_EVENT = 'schulkern.epochs.v1.LevelBandsChanged';

/**
 * The workload bands of every level (slice 2D.25; REQ-CUST-ACAD-048): the school admin reads and saves them. `changes`
 * moves with a change of the bands (another window of the admin), of the settings (the levels may have changed) and a reload
 * the stream asks for.
 */
@Injectable()
export class LevelBandsApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = CatalogServiceDefinition;
  readonly changes = signal(0);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [
      events?.of(BANDS_EVENT).subscribe(bump),
      events?.of(SETTINGS_CHANGED).subscribe(bump),
      events?.snapshots.subscribe(bump),
    ];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }

  /** The levels in the order of their grades, each with its bands. */
  async list(): Promise<LevelBands[]> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.listLevelWorkloadBands, {}),
    );
    return answer.levels;
  }

  /** Saves the whole list of one level (`opened` is the level the form was opened with); the level after the save and when the server saved it. */
  async save(
    idempotencyKey: string,
    levelId: string,
    bands: readonly LevelBand[],
    opened: LevelBands | undefined,
  ): Promise<{ level: LevelBands | undefined; savedAt: Date | undefined }> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.saveLevelWorkloadBands, {
        idempotencyKey,
        levelId,
        bands: [...bands],
        opened,
      }),
    );
    return { level: answer.level, savedAt: answer.savedAt };
  }
}
