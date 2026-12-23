import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import {
  CopySchoolDatesResponse,
  DateKind,
  GetStaffPlacesResponse,
  ListDateLettersResponse,
  ListSchoolDatesResponse,
  SaveSchoolDateResponse,
  SchoolDate,
  SchoolDatesServiceDefinition,
  SchoolPlace,
} from '../../../gen/schulkern/core/v1/dates';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { Commands } from '../rpc/attempt';
import { EventStream } from '../rpc/events';

const EVENTS = ['schulkern.core.v1.SchoolDatesChanged', 'schulkern.core.v1.SchoolSettingsChanged'];

/** The view of a person with several roles, which the client fills in where it matters (core/rpc/view.ts). */
const view = Role.ROLE_UNSPECIFIED;

/** The dates of the school year (SchoolDatesService). `changes` moves when something about them changed, so an open page reads again. */
@Injectable()
export class DatesApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly rpc = SchoolDatesServiceDefinition;
  private readonly commands = new Commands();
  readonly changes = signal(0);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [...EVENTS.map((type) => events?.of(type).subscribe(bump)), events?.snapshots.subscribe(bump)];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }

  list(yearId: string): Promise<ListSchoolDatesResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.listSchoolDates, { yearId, view }));
  }

  save(yearId: string, date: SchoolDate): Promise<SaveSchoolDateResponse> {
    return this.commands.send('save', { yearId, date }, (r) =>
      this.transport.request(this.rpc, this.rpc.methods.saveSchoolDate, r),
    );
  }

  async remove(date: SchoolDate): Promise<number> {
    const answer = await this.commands.send('remove', { id: date.id, rowVersion: date.rowVersion }, (r) =>
      this.transport.request(this.rpc, this.rpc.methods.removeSchoolDate, r),
    );
    return answer.told;
  }

  /** Copies one date, or with '' every date, into the next school year. */
  copy(yearId: string, dateId: string): Promise<CopySchoolDatesResponse> {
    return this.commands.send('copy', { yearId, dateId }, (r) =>
      this.transport.request(this.rpc, this.rpc.methods.copySchoolDates, r),
    );
  }

  async release(yearId: string, dateIds: string[]): Promise<number> {
    const answer = await this.commands.send('release', { yearId, dateIds }, (r) =>
      this.transport.request(this.rpc, this.rpc.methods.releaseSchoolDates, r),
    );
    return answer.released;
  }

  async saveKind(kind: DateKind): Promise<void> {
    await this.commands.send('saveKind', { kind }, (r) =>
      this.transport.request(this.rpc, this.rpc.methods.saveDateKind, r),
    );
  }

  async removeKind(id: string): Promise<number> {
    const answer = await this.commands.send('removeKind', { id }, (r) =>
      this.transport.request(this.rpc, this.rpc.methods.removeDateKind, r),
    );
    return answer.kept;
  }

  places(userId: string): Promise<GetStaffPlacesResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.getStaffPlaces, { userId }));
  }

  async savePlaces(userId: string, places: SchoolPlace[], opened: SchoolPlace[]): Promise<void> {
    await this.commands.send('savePlaces', { userId, places, opened }, (r) =>
      this.transport.request(this.rpc, this.rpc.methods.saveStaffPlaces, r),
    );
  }

  letters(yearId: string): Promise<ListDateLettersResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.listDateLetters, { yearId }));
  }

  /** Notes the day a family received the letter; without a day it takes it back. */
  async setLetter(yearId: string, studentIds: string[], receivedOn: LocalDate | undefined): Promise<void> {
    await this.commands.send('setLetter', { yearId, studentIds, receivedOn }, (r) =>
      this.transport.request(this.rpc, this.rpc.methods.setDateLetter, r),
    );
  }
}
