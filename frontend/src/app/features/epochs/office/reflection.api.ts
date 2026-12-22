import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  GetReflectionCatalogResponse,
  ReflectionCatalogServiceDefinition,
  type ReflectionItem,
  SaveReflectionCatalogResponse,
} from '../../../../gen/schulkern/epochs/v1/reflections';
import { EventStream } from '../../../core/rpc/events';

/** The live event of a change of the questions (scope school; slice 2F.11). */
const CATALOG_EVENT = 'schulkern.epochs.v1.ReflectionCatalogChanged';

/** The three lists of a set of questions. */
export interface QuestionLists {
  scale: ReflectionItem[];
  statements: ReflectionItem[];
  questions: ReflectionItem[];
}

/**
 * The questions of the weekly and epoch reflection (slice 2F.11; REQ-CUST-ACAD-057): the school admin reads and saves them. `changes`
 * moves with a change (another window of the admin) and a reload the stream asks for.
 */
@Injectable()
export class ReflectionApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = ReflectionCatalogServiceDefinition;
  readonly changes = signal(0);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [events?.of(CATALOG_EVENT).subscribe(bump), events?.snapshots.subscribe(bump)];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }

  read(): Promise<GetReflectionCatalogResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getReflectionCatalog, {}));
  }

  /** Saves the whole set; `catalogId` is the version that was opened (ABORTED `stale` when another one holds meanwhile). */
  save(idempotencyKey: string, catalogId: string, lists: QuestionLists): Promise<SaveReflectionCatalogResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.saveReflectionCatalog, {
        idempotencyKey,
        catalogId,
        ...lists,
      }),
    );
  }
}
