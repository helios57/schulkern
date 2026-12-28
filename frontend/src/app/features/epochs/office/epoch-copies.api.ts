import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  ChangeTakenAlongResponse,
  EpochCopyServiceDefinition,
  EpochCopy,
  GetTakenAlongResponse,
  ListEpochCopiesResponse,
  SaveEpochPreparersResponse,
  UndoEpochCopyResponse,
} from '../../../../gen/schulkern/epochs/v1/epoch_copies';
import { EventStream } from '../../../core/rpc/events';

/** The live event of a copy, of its undo, of the children taken along and of who prepares epochs. */
export const EPOCH_COPY_EVENT = 'schulkern.epochs.v1.EpochCopyChanged';

/** The copies of whole epochs, the children taken along and who prepares epochs (issue 559; REQ-CUST-ACAD-104, -105). */
@Injectable()
export class EpochCopiesApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = EpochCopyServiceDefinition;
  /** Moves with every live change; a page reads again. */
  readonly changes = signal(0);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [events?.of(EPOCH_COPY_EVENT).subscribe(bump), events?.snapshots.subscribe(bump)];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }

  list(): Promise<ListEpochCopiesResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.listEpochCopies, {}));
  }

  /** Takes back the copy as it was seen; a newer one, or one with other edited drafts, is refused with ABORTED "stale". */
  undo(idempotencyKey: string, { epochId, copyId, edited }: EpochCopy): Promise<UndoEpochCopyResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.undoEpochCopy, {
        idempotencyKey,
        epochId,
        copyId,
        edited,
      }),
    );
  }

  /** Names who prepares epochs, the whole list at once, made from the list of that version. */
  savePreparers(userIds: string[], rowVersion: bigint): Promise<SaveEpochPreparersResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.saveEpochPreparers, {
        idempotencyKey: crypto.randomUUID(),
        userIds,
        rowVersion,
      }),
    );
  }

  taken(epochId: string): Promise<GetTakenAlongResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getTakenAlong, { epochId }));
  }

  change(offeringId: string, studentId: string, taken: boolean): Promise<ChangeTakenAlongResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.changeTakenAlong, {
        idempotencyKey: crypto.randomUUID(),
        offeringId,
        studentId,
        taken,
      }),
    );
  }
}
