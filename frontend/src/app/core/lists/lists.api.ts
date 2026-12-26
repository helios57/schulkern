import type { ListSearch as Printed } from '../../../gen/schulkern/common/v1/types';
import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom, toArray } from 'rxjs';
import {
  ClassListChild,
  CoachListChild,
  ContactListServiceDefinition,
  ContactRole,
  GetContactPersonsResponse,
  GetContactRolesResponse,
  ListCoach,
  ListFile,
  ListHead,
  ListKind,
  ListPlace,
  PhoneListChild,
  RoleHolder,
} from '../../../gen/schulkern/core/v1/lists';
import { MasterDataServiceDefinition } from '../../../gen/schulkern/core/v1/people';
import { PEOPLE_EVENT } from '../people/people.api';
import { EventStream } from '../rpc/events';
import type { PlaceChoice } from './place-filter';

/** The telephone list as it was read: what it is narrowed to, and every child the reader may see. */
export interface PhoneList {
  readonly head: ListHead;
  readonly children: readonly PhoneListChild[];
}

/** The class list of a school year: what it is narrowed to, the years to choose, and every child the reader may see. */
export interface ClassList {
  readonly head: ListHead;
  readonly years: readonly ListPlace[];
  readonly yearId: string;
  /** The year in preparation when it is among the years; else empty. */
  readonly preparedYearId: string;
  readonly children: readonly ClassListChild[];
  /** She reads the classes of the year in preparation and not who is the coach. */
  readonly coachesHidden: boolean;
}

/** The coach list of a school year: the coaches in its order, every child the reader may see, and whether she may change a coach. */
export interface CoachList {
  readonly head: ListHead;
  readonly years: readonly ListPlace[];
  readonly yearId: string;
  /** The year in preparation when it is among the years; else empty. */
  readonly preparedYearId: string;
  readonly canChange: boolean;
  readonly coaches: readonly ListCoach[];
  readonly children: readonly CoachListChild[];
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

/** The live event of the lists for the teachers and the office: a child or a contact person changed. */
export const LISTS_EVENT = 'schulkern.core.v1.ContactListsChanged';
/** The live events of a year in preparation: for the office, and for whoever of the team has a part of it. */
const NEXT_YEAR_EVENTS = ['schulkern.core.v1.YearPreparationChanged', 'schulkern.core.v1.YearPartChanged'];

/** The lists of the school (ContactListService). `changes` moves when a child or a contact person changed and when the stream starts anew. */
@Injectable()
export class ListsApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = ContactListServiceDefinition;
  readonly changes = signal(0);

  constructor() {
    const events = inject(EventStream);
    const moved = () => this.changes.update((n) => n + 1);
    const subscriptions = [
      events.of(PEOPLE_EVENT).subscribe(moved),
      events.of(LISTS_EVENT).subscribe(moved),
      ...NEXT_YEAR_EVENTS.map((type) => events.of(type).subscribe(moved)),
      events.snapshots.subscribe(moved),
    ];
    inject(DestroyRef).onDestroy(() => subscriptions.forEach((s) => s.unsubscribe()));
  }

  async phones(): Promise<PhoneList> {
    const pieces = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.getPhoneList, {}).pipe(toArray()),
    );
    return { head: ListHead.fromPartial(pieces[0]?.head ?? {}), children: pieces.flatMap((p) => p.children) };
  }

  /** The PDF of the children, in the order of the page. */
  async phonesPdf(choice: PlaceChoice, studentIds: string[], search?: Printed) {
    const pieces = await firstValueFrom(
      this.transport
        .request(this.service, this.service.methods.exportPhoneList, { ...choice, studentIds, search })
        .pipe(toArray()),
    );
    return pdfOf(pieces.map((p) => p.file!));
  }

  /** The class list of a school year, '' for the running one. */
  async classes(yearId: string): Promise<ClassList> {
    const pieces = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.getClassList, { yearId }).pipe(toArray()),
    );
    const first = pieces[0];
    return {
      head: ListHead.fromPartial(first?.head ?? {}),
      years: first?.years ?? [],
      yearId: first?.yearId ?? '',
      preparedYearId: first?.preparedYearId ?? '',
      coachesHidden: first?.coachesHidden ?? false,
      children: pieces.flatMap((p) => p.children),
    };
  }

  /** The PDF of the children, in the order of the page. */
  async classesPdf(yearId: string, choice: PlaceChoice, studentIds: string[], withCoach: boolean, search?: Printed) {
    const request = { yearId, ...choice, studentIds, withCoach, search };
    const pieces = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.exportClassListPdf, request).pipe(toArray()),
    );
    return pdfOf(pieces.map((p) => p.file!));
  }

  /** The coach list of a school year, '' for the running one. */
  async coaches(yearId: string): Promise<CoachList> {
    const pieces = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.getCoachList, { yearId }).pipe(toArray()),
    );
    const first = pieces[0];
    return {
      head: ListHead.fromPartial(first?.head ?? {}),
      years: first?.years ?? [],
      yearId: first?.yearId ?? '',
      preparedYearId: first?.preparedYearId ?? '',
      canChange: first?.canChange ?? false,
      coaches: first?.coaches ?? [],
      children: pieces.flatMap((p) => p.children),
    };
  }

  async coachesPdf(yearId: string, choice: PlaceChoice, coachUserId: string, pagePerCoach: boolean, search?: Printed) {
    const request = { yearId, ...choice, coachUserId, pagePerCoach, search };
    const pieces = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.exportCoachListPdf, request).pipe(toArray()),
    );
    return pdfOf(pieces.map((p) => p.file!));
  }

  /** Changes the coach of a child in her row; the answer names the change for the undo of the next minute. */
  async moveCoach(studentId: string, coachUserId: string, message: string): Promise<string> {
    const people = MasterDataServiceDefinition;
    const request = {
      idempotencyKey: crypto.randomUUID(),
      studentIds: [studentId],
      coachUserId,
      message,
      undoable: true,
    };
    return (await firstValueFrom(this.transport.request(people, people.methods.moveCoachees, request))).moveId;
  }

  /** Whether an earlier change of the same minute stands again and is still to be told. */
  async undoCoach(studentId: string, moveId: string, coachUserId: string): Promise<boolean> {
    const people = MasterDataServiceDefinition;
    const request = { idempotencyKey: crypto.randomUUID(), studentId, moveId, coachUserId };
    return (await firstValueFrom(this.transport.request(people, people.methods.undoCoachMove, request))).pending;
  }

  /** Keeps the choice of the site and the level for this person and this list. */
  async choose(list: ListKind, choice: PlaceChoice): Promise<void> {
    await firstValueFrom(
      this.transport.request(this.service, this.service.methods.setListScope, {
        idempotencyKey: crypto.randomUUID(),
        list,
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

  /** Takes the role away from an emergency contact; the parents are told. */
  async clearRole(studentId: string, contactId: string): Promise<void> {
    const request = { idempotencyKey: crypto.randomUUID(), studentId, contactId };
    await firstValueFrom(this.transport.request(this.service, this.service.methods.clearContactRole, request));
  }

  /** Who has a role, by the name of the child. */
  async holders(roleId: string): Promise<readonly RoleHolder[]> {
    return (await firstValueFrom(this.transport.request(this.service, this.service.methods.getRoleHolders, { roleId })))
      .holders;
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
