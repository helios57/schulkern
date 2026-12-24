import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom, toArray } from 'rxjs';
import { ContactListServiceDefinition, ListHead, ListKind } from '../../../gen/schulkern/core/v1/lists';
import {
  DecideImportantInfoReportRequest,
  EmergencyListChild,
  EmergencyListServiceDefinition,
  GetEmergencyListSettingsResponse,
  GetEmergencyListTasksResponse,
  GetImportantInfoResponse,
  ImportantInfoChanged,
  PrintEmergencyListRequest,
  ReportImportantInfoRequest,
  SaveEmergencyListSettingsRequest,
  SaveImportantInfoResponse,
} from '../../../gen/schulkern/health/v1/emergency_list';
import { LISTS_EVENT, pdfOf } from '../../core/lists/lists.api';
import type { PlaceChoice } from '../../core/lists/place-filter';
import { PEOPLE_EVENT } from '../../core/people/people.api';
import { EventStream } from '../../core/rpc/events';
import { SETTINGS_CHANGED } from '../../core/rpc/session.store';

const IMPORTANT_EVENT = 'schulkern.health.v1.ImportantInfoChanged';

/** The emergency list as it was read. */
export interface EmergencyListData {
  readonly head: ListHead;
  readonly children: readonly EmergencyListChild[];
}

/**
 * The important information of a child and the emergency list (EmergencyListService, slice 9B.16). `changes` moves with everything the list shows,
 * `prints` with a list that was printed or taken down, its foot, and the settings that a print shows, like the name of a class (the list itself is not read again for it: every look is an entry of the access log), `info`
 * holds the child whose information changed last ('' for anyone); a new object for each change. No text is kept here.
 */
@Injectable()
export class EmergencyListApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly rpc = EmergencyListServiceDefinition;
  readonly changes = signal(0);
  readonly prints = signal(0);
  readonly info = signal<{ readonly studentId: string } | null>(null);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const moved = () => this.changes.update((n) => n + 1);
    const subscriptions = [
      events?.of(IMPORTANT_EVENT).subscribe((e) => {
        const { studentId } = ImportantInfoChanged.decode(e.payload);
        if (!studentId) return this.prints.update((n) => n + 1);
        this.info.set({ studentId });
        moved();
      }),
      events?.of(PEOPLE_EVENT).subscribe(moved),
      events?.of(SETTINGS_CHANGED).subscribe(() => this.prints.update((n) => n + 1)),
      events?.of(LISTS_EVENT).subscribe(moved),
      events?.snapshots.subscribe(() => {
        this.info.set({ studentId: '' });
        moved();
      }),
    ];
    inject(DestroyRef).onDestroy(() => subscriptions.forEach((s) => s?.unsubscribe()));
  }

  important(studentId: string): Promise<GetImportantInfoResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.getImportantInfo, { studentId }));
  }

  save(
    idempotencyKey: string,
    studentId: string,
    rowVersion: bigint,
    text: string,
  ): Promise<SaveImportantInfoResponse> {
    const request = { idempotencyKey, studentId, rowVersion, text };
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.saveImportantInfo, request));
  }

  async report(request: ReportImportantInfoRequest): Promise<void> {
    await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.reportImportantInfo, request));
  }

  async decide(request: DecideImportantInfoReportRequest): Promise<void> {
    await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.decideImportantInfoReport, request));
  }

  async agree(idempotencyKey: string, studentId: string, agree: boolean): Promise<void> {
    const request = { idempotencyKey, studentId, agree };
    await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.setEmergencyListConsent, request));
  }

  async list(): Promise<EmergencyListData> {
    const pieces = await firstValueFrom(
      this.transport.request(this.rpc, this.rpc.methods.getEmergencyList, {}).pipe(toArray()),
    );
    return { head: ListHead.fromPartial(pieces[0]?.head ?? {}), children: pieces.flatMap((p) => p.children) };
  }

  /** The PDF of the narrowed list; the print is noted. */
  async print(request: PrintEmergencyListRequest) {
    const pieces = await firstValueFrom(
      this.transport.request(this.rpc, this.rpc.methods.printEmergencyList, request).pipe(toArray()),
    );
    return pdfOf(pieces.map((p) => p.file!));
  }

  tasks(): Promise<GetEmergencyListTasksResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.getEmergencyListTasks, {}));
  }

  async takeDown(printId: string): Promise<void> {
    const request = { idempotencyKey: crypto.randomUUID(), printId };
    await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.takeDownEmergencyList, request));
  }

  settings(): Promise<GetEmergencyListSettingsResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.getEmergencyListSettings, {}));
  }

  async saveSettings(request: SaveEmergencyListSettingsRequest): Promise<Date | undefined> {
    return (await firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.saveEmergencyListSettings, request)))
      .savedAt;
  }

  /** Keeps the choice of the site and the level for this person and this list. */
  async choose(choice: PlaceChoice): Promise<void> {
    const lists = ContactListServiceDefinition;
    await firstValueFrom(
      this.transport.request(lists, lists.methods.setListScope, {
        idempotencyKey: crypto.randomUUID(),
        list: ListKind.LIST_KIND_EMERGENCY,
        ...choice,
      }),
    );
  }
}
