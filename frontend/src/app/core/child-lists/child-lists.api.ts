import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom, toArray } from 'rxjs';
import type { ListSearch as Printed } from '../../../gen/schulkern/common/v1/types';
import {
  ChildListDefinition,
  ChildListRow,
  ChildListServiceDefinition,
  ChildListTable,
  ListChildListsResponse,
  SaveChildListResponse,
} from '../../../gen/schulkern/core/v1/child_lists';
import type { ChildValue } from '../../../gen/schulkern/core/v1/family_form';
import { ContactListServiceDefinition, ListKind } from '../../../gen/schulkern/core/v1/lists';
import { LISTS_EVENT, pdfOf } from '../lists/lists.api';
import type { PlaceChoice } from '../lists/place-filter';
import { PEOPLE_EVENT } from '../people/people.api';
import { EventStream } from '../rpc/events';

const CHILD_LISTS_EVENT = 'schulkern.core.v1.ChildListsChanged';

/** Which list: a saved one, or one as it is being put together; and the site and level. */
export interface AskedList extends PlaceChoice {
  readonly listId: string;
  readonly definition: ChildListDefinition | undefined;
}

export interface WorkedOut {
  readonly table: ChildListTable;
  readonly rows: readonly ChildListRow[];
}

/** The lists the team puts together (ChildListService). `changes` moves when a list or a child changed and when the stream starts anew. */
@Injectable()
export class ChildListsApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly rpc = ChildListServiceDefinition;
  /** This opening of the page: what the log keeps of it stands there once. */
  private readonly openingId = crypto.randomUUID();
  readonly changes = signal(0);

  constructor() {
    const events = inject(EventStream);
    const moved = () => this.changes.update((n) => n + 1);
    const subscriptions = [
      ...[CHILD_LISTS_EVENT, PEOPLE_EVENT, LISTS_EVENT].map((type) => events.of(type).subscribe(moved)),
      events.snapshots.subscribe(moved),
    ];
    inject(DestroyRef).onDestroy(() => subscriptions.forEach((s) => s.unsubscribe()));
  }

  lists(): Promise<ListChildListsResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.listChildLists, {}));
  }

  async read(asked: AskedList): Promise<WorkedOut> {
    const pieces = await firstValueFrom(
      this.transport
        .request(this.rpc, this.rpc.methods.readChildList, { ...asked, openingId: this.openingId })
        .pipe(toArray()),
    );
    return { table: ChildListTable.fromPartial(pieces[0]?.table ?? {}), rows: pieces.flatMap((p) => p.rows) };
  }

  async print(asked: AskedList, search?: Printed) {
    const pieces = await firstValueFrom(
      this.transport
        .request(this.rpc, this.rpc.methods.printChildList, { list: { ...asked, openingId: '' }, search })
        .pipe(toArray()),
    );
    return pdfOf(pieces.map((p) => p.file!));
  }

  save(
    listId: string,
    rowVersion: bigint,
    template: boolean,
    definition: ChildListDefinition,
  ): Promise<SaveChildListResponse> {
    const request = { idempotencyKey: crypto.randomUUID(), listId, rowVersion, template, definition };
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.saveChildList, request));
  }

  /** Who else of the team has the list from now on. */
  async share(listId: string, userIds: readonly string[]): Promise<void> {
    const request = { idempotencyKey: crypto.randomUUID(), listId, userIds: [...userIds] };
    await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.shareChildList, request));
  }

  /** Enters an answer to an own field; without a value it is taken away. */
  async fill(
    listId: string,
    fieldId: string,
    studentId: string,
    unitId: string,
    value: ChildValue | undefined,
  ): Promise<void> {
    const request = { idempotencyKey: crypto.randomUUID(), listId, fieldId, studentId, unitId, value };
    await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.fillChildList, request));
  }

  async remove(listId: string, rowVersion: bigint): Promise<void> {
    const request = { idempotencyKey: crypto.randomUUID(), listId, rowVersion };
    await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.deleteChildList, request));
  }

  /** Keeps the choice of the site and the level for this person and these lists. */
  async choose(choice: PlaceChoice): Promise<void> {
    const lists = ContactListServiceDefinition;
    const request = { idempotencyKey: crypto.randomUUID(), list: ListKind.LIST_KIND_OWN, ...choice };
    await firstValueFrom(this.transport.request(lists, lists.methods.setListScope, request));
  }
}
