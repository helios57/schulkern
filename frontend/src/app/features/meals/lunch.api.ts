import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom, toArray } from 'rxjs';
import { ContactListServiceDefinition, ListKind } from '../../../gen/schulkern/core/v1/lists';
import { ListSearch, LocalDate } from '../../../gen/schulkern/common/v1/types';
import {
  GetLunchListRequest,
  GetLunchListResponse,
  LunchListServiceDefinition,
} from '../../../gen/schulkern/meals/v1/lunch_list';
import type { PlaceChoice } from '../../core/lists/place-filter';
import { pdfOf } from '../../core/lists/lists.api';
import { EventStream } from '../../core/rpc/events';
import { SETTINGS_CHANGED } from '../../core/rpc/session.store';

/** Whatever changes who eats or who is there: a lunch, an absence, half-days, a plan or a visit, the settings, the names and tags, the dishes. */
const EVENTS = [
  'schulkern.meals.v1.LunchListChanged',
  'schulkern.meals.v1.MealSettingsChanged',
  'schulkern.meals.v1.MenuChanged',
  'schulkern.core.v1.KitchenListChanged',
  'schulkern.core.v1.ContactListsChanged',
  'schulkern.core.v1.OnsiteChanged',
  SETTINGS_CHANGED,
];

/** The lunch list (LunchListService, slice 7B.7; board LunchList). `changes` moves with every live change and every reload the stream asks for. */
@Injectable()
export class LunchApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly rpc = LunchListServiceDefinition;
  readonly changes = signal(0);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [...EVENTS.map((type) => events?.of(type).subscribe(bump)), events?.snapshots.subscribe(bump)];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }

  list(request: GetLunchListRequest): Promise<GetLunchListResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.getLunchList, request));
  }

  async week(day: LocalDate, choice: PlaceChoice, search?: ListSearch): Promise<ReturnType<typeof pdfOf>> {
    return pdfOf(
      await firstValueFrom(
        this.transport.request(this.rpc, this.rpc.methods.exportLunchWeek, { day, ...choice, search }).pipe(toArray()),
      ),
    );
  }

  /** Keeps the choice of the site and the level for this person and this list. */
  async choose(choice: PlaceChoice): Promise<void> {
    const lists = ContactListServiceDefinition;
    await firstValueFrom(
      this.transport.request(lists, lists.methods.setListScope, {
        idempotencyKey: crypto.randomUUID(),
        list: ListKind.LIST_KIND_LUNCH,
        ...choice,
      }),
    );
  }
}
