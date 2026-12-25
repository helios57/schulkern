import type { ListSearch } from '../../../gen/schulkern/common/v1/types';
import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  ExportPhoneListPdfResponse,
  GetPhoneEntriesResponse,
  GetPhoneListResponse,
  GetSchoolPhoneListResponse,
  PhoneEntry,
  PhoneListPer,
  PhoneListServiceDefinition,
} from '../../../gen/schulkern/comm/v1/phone_list';
import { Commands } from '../../core/rpc/attempt';
import { EventStream } from '../../core/rpc/events';
import { CHILDREN_EVENT } from '../../core/shell/children-event';

/** The live events that change a list: a number released or withdrawn, the settings of the school, and the children and rights of the guardian. */
const EVENTS = ['schulkern.comm.v1.PhoneListChanged', 'schulkern.comm.v1.CommSettingsChanged', CHILDREN_EVENT];

/** What a number is released for. */
export interface Release {
  readonly studentId: string;
  /** The entry to change; undefined for a new one. */
  readonly entry?: PhoneEntry;
  readonly label: string;
  readonly number: string;
  /** The text she read: its version, and whom the list was for in it. */
  readonly textVersion: number;
  readonly per: PhoneListPer;
}

/** *Telefonnummern zum Abmachen* (PhoneListService, slice 9B.8); `changes` moves with every live change. */
@Injectable()
export class PhoneApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = PhoneListServiceDefinition;
  private readonly methods = PhoneListServiceDefinition.methods;
  private readonly commands = new Commands();
  readonly changes = signal(0);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [...EVENTS.map((type) => events?.of(type).subscribe(bump)), events?.snapshots.subscribe(bump)];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }

  /** A list for a guardian, '' for the first one of her children. */
  list(listId: string): Promise<GetPhoneListResponse> {
    return firstValueFrom(this.transport.request(this.service, this.methods.getPhoneList, { listId }));
  }

  /** Every list, for the staff. */
  school(): Promise<GetSchoolPhoneListResponse> {
    return firstValueFrom(this.transport.request(this.service, this.methods.getSchoolPhoneList, {}));
  }

  /** The entries of her own children ('' as a guardian) or of one child (the office). */
  entries(studentId: string): Promise<GetPhoneEntriesResponse> {
    return firstValueFrom(this.transport.request(this.service, this.methods.getPhoneEntries, { studentId }));
  }

  pdf(request: {
    listId: string;
    siteId: string;
    levelId: string;
    search?: ListSearch;
  }): Promise<ExportPhoneListPdfResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.methods.exportPhoneListPdf, { search: undefined, ...request }),
    );
  }

  async save(r: Release): Promise<void> {
    const { entry, ...rest } = r;
    await this.commands.send(
      'savePhoneEntry',
      { ...rest, entryId: entry?.id ?? '', version: entry?.version ?? 0n },
      (request) => this.transport.request(this.service, this.methods.savePhoneEntry, request),
    );
  }

  async remove(entryId: string): Promise<void> {
    await this.commands.send('removePhoneEntry', { entryId }, (request) =>
      this.transport.request(this.service, this.methods.removePhoneEntry, request),
    );
  }

  /** She has read these entries of the office. */
  async confirm(entries: { id: string; version: bigint }[]): Promise<void> {
    await this.commands.send('confirmPhoneEntries', { entries }, (request) =>
      this.transport.request(this.service, this.methods.confirmPhoneEntries, request),
    );
  }
}
