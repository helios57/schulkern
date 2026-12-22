import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom, toArray } from 'rxjs';
import {
  ContactListServiceDefinition,
  ContactRole,
  GetContactPersonsResponse,
  GetContactRolesResponse,
  ListFile,
  ListHead,
  PhoneListChild,
} from '../../../gen/schulkern/core/v1/lists';
import { PEOPLE_EVENT } from '../people/people.api';
import { EventStream } from '../rpc/events';
import type { PlaceChoice } from './place-filter';

/** The telephone list as it was read: what it is narrowed to, and every child the reader may see. */
export interface PhoneList {
  readonly head: ListHead;
  readonly children: readonly PhoneListChild[];
}

/** The pieces of a file put together, ready for saveFile. */
export function pdfOf(pieces: readonly ListFile[]): { data: Uint8Array; contentType: string; fileName: string } {
  const data = new Uint8Array(pieces.reduce((n, p) => n + p.data.length, 0));
  let at = 0;
  for (const p of pieces) {
    data.set(p.data, at);
    at += p.data.length;
  }
  return { data, contentType: 'application/pdf', fileName: pieces[0]?.fileName ?? '' };
}

/** The lists of the school (ContactListService). `changes` moves when the people changed (the office hears it) and when the stream starts anew. */
@Injectable()
export class ListsApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = ContactListServiceDefinition;
  readonly changes = signal(0);

  constructor() {
    const events = inject(EventStream);
    const moved = () => this.changes.update((n) => n + 1);
    const subscriptions = [events.of(PEOPLE_EVENT).subscribe(moved), events.snapshots.subscribe(moved)];
    inject(DestroyRef).onDestroy(() => subscriptions.forEach((s) => s.unsubscribe()));
  }

  async phones(): Promise<PhoneList> {
    const pieces = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.getPhoneList, {}).pipe(toArray()),
    );
    return { head: ListHead.fromPartial(pieces[0]?.head ?? {}), children: pieces.flatMap((p) => p.children) };
  }

  /** The PDF of the children, in the order of the page. */
  async phonesPdf(choice: PlaceChoice, studentIds: string[]) {
    const pieces = await firstValueFrom(
      this.transport
        .request(this.service, this.service.methods.exportPhoneList, { ...choice, studentIds })
        .pipe(toArray()),
    );
    return pdfOf(pieces.map((p) => p.file!));
  }

  /** Keeps the choice of the site and the level for this person, for both lists. */
  async choose(choice: PlaceChoice): Promise<void> {
    await firstValueFrom(
      this.transport.request(this.service, this.service.methods.setListScope, {
        idempotencyKey: crypto.randomUUID(),
        ...choice,
      }),
    );
  }

  persons(studentId: string): Promise<GetContactPersonsResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getContactPersons, { studentId }));
  }

  async setGuardianRole(studentId: string, guardianId: string, roleId: string): Promise<void> {
    const request = { idempotencyKey: crypto.randomUUID(), studentId, guardianId, roleId };
    await firstValueFrom(this.transport.request(this.service, this.service.methods.setGuardianRole, request));
  }

  roles(): Promise<GetContactRolesResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getContactRoles, {}));
  }

  async saveRoles(expectedVersion: bigint, roles: ContactRole[]): Promise<void> {
    const request = { idempotencyKey: crypto.randomUUID(), expectedVersion, roles };
    await firstValueFrom(this.transport.request(this.service, this.service.methods.saveContactRoles, request));
  }

  async saveSettings(expectedVersion: bigint, teachersOwnSite: boolean): Promise<void> {
    const request = { idempotencyKey: crypto.randomUUID(), expectedVersion, teachersOwnSite };
    await firstValueFrom(this.transport.request(this.service, this.service.methods.saveContactListSettings, request));
  }
}
