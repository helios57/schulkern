import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom, toArray } from 'rxjs';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import {
  ChangeDateTeamResponse,
  CopySchoolDatesResponse,
  DateKind,
  GetDateLetterRequest,
  GetDateLetterResponse,
  GetStaffPlacesResponse,
  HolidayFileEntry,
  ImportHolidayFileResponse,
  LetterFamily,
  ListDateLettersResponse,
  ListSchoolDatesResponse,
  PreviewHolidayFileResponse,
  ReleaseSchoolDatesResponse,
  SaveSchoolDateResponse,
  SchoolDate,
  SchoolDatesServiceDefinition,
  SchoolPlace,
} from '../../../gen/schulkern/core/v1/dates';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { pdfOf } from '../lists/lists.api';
import { Commands } from '../rpc/attempt';
import { EventStream } from '../rpc/events';

const EVENTS = [
  'schulkern.core.v1.SchoolDatesChanged',
  'schulkern.core.v1.SchoolSettingsChanged',
  'schulkern.core.v1.YearPartChanged',
];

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

  /** correction: the day was typed wrong and did not move, so nobody hears of it. */
  save(yearId: string, date: SchoolDate, correction: boolean): Promise<SaveSchoolDateResponse> {
    return this.commands.send('save', { yearId, date, correction }, (r) =>
      this.transport.request(this.rpc, this.rpc.methods.saveSchoolDate, r),
    );
  }

  async remove(date: SchoolDate): Promise<number> {
    const answer = await this.commands.send('remove', { id: date.id, rowVersion: date.rowVersion }, (r) =>
      this.transport.request(this.rpc, this.rpc.methods.removeSchoolDate, r),
    );
    return answer.told;
  }

  /** Who of the team is there on a date: enters and takes off; returns how many were told and who was left out. */
  team(dateId: string, addUserIds: string[], removeUserIds: string[]): Promise<ChangeDateTeamResponse> {
    return this.commands.send('team', { dateId, addUserIds, removeUserIds, view }, (r) =>
      this.transport.request(this.rpc, this.rpc.methods.changeDateTeam, r),
    );
  }

  /** Copies one date, or with '' every date, into the next school year. */
  copy(yearId: string, dateId: string): Promise<CopySchoolDatesResponse> {
    return this.commands.send('copy', { yearId, dateId }, (r) =>
      this.transport.request(this.rpc, this.rpc.methods.copySchoolDates, r),
    );
  }

  release(yearId: string, dateIds: string[], overwriteIds: string[]): Promise<ReleaseSchoolDatesResponse> {
    return this.commands.send('release', { yearId, dateIds, overwriteIds }, (r) =>
      this.transport.request(this.rpc, this.rpc.methods.releaseSchoolDates, r),
    );
  }

  /** Compares a calendar file with the holidays of a school year; nothing is written. */
  holidayFile(yearId: string, file: Uint8Array): Promise<PreviewHolidayFileResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.previewHolidayFile, { yearId, file }));
  }

  /** Takes the chosen entries of the preview over as drafts. */
  takeHolidays(
    yearId: string,
    file: Uint8Array,
    chosen: readonly HolidayFileEntry[],
  ): Promise<ImportHolidayFileResponse> {
    const choices = chosen.map(({ key, state, rowVersion }) => ({ key, state, rowVersion }));
    return this.commands.send('import', { yearId, file, choices }, (r) =>
      this.transport.request(this.rpc, this.rpc.methods.importHolidayFile, r),
    );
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

  /** Notes the day the recipients of a letter received it; without a day it takes it back. */
  async setLetter(yearId: string, letter: LetterFamily, receivedOn: LocalDate | undefined): Promise<void> {
    const { guardianIds } = letter;
    const studentIds = letter.children.map((c) => c.id);
    await this.commands.send('setLetter', { yearId, studentIds, guardianIds, receivedOn }, (r) =>
      this.transport.request(this.rpc, this.rpc.methods.setDateLetter, r),
    );
  }

  /** The letter with the dates, of a family or of a site and a level. */
  letter(of: GetDateLetterRequest): Promise<GetDateLetterResponse> {
    return firstValueFrom(this.transport.request(this.rpc, this.rpc.methods.getDateLetter, of));
  }

  async letterPdf(letter: GetDateLetterRequest) {
    const pieces = await firstValueFrom(
      this.transport.request(this.rpc, this.rpc.methods.exportDateLetterPdf, { letter }).pipe(toArray()),
    );
    return pdfOf(pieces.map((p) => p.file!));
  }

  async saveLetterText(yearId: string, text: string, textVersion: bigint): Promise<void> {
    await this.commands.send('letterText', { yearId, text, textVersion }, (r) =>
      this.transport.request(this.rpc, this.rpc.methods.saveDateLetterText, r),
    );
  }
}
