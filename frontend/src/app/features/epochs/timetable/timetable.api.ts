import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { ExportFile } from '../../../../gen/schulkern/epochs/v1/exports';
import {
  GetTimetableRequest,
  GetTimetableResponse,
  GetTimetableSettingsResponse,
  ListFreeStudentsResponse,
  TimetableParticipant,
  TimetableServiceDefinition,
} from '../../../../gen/schulkern/epochs/v1/timetable';
import { EventStream, HALF_DAYS_EVENT } from '../../../core/rpc/events';

/** The live event of the setting *Angebote nach Zeitfenstern für Kinder und Eltern*. */
const SETTINGS_EVENT = 'schulkern.epochs.v1.TimetableSettingsChanged';
/** The live events of the coaching appointments, which make somebody free or not (scopes: the office and every teacher among others). */
const COACHING_EVENTS = [
  'schulkern.epochs.v1.CoachingAppointmentChanged',
  'schulkern.epochs.v1.CoachingSettingsChanged',
];

/**
 * The timetable of all offerings of an epoch (wish 356; REQ-CUST-ACAD-059): the view of staff and of a student, its PDF, the
 * participants for staff, and the setting that shows it to families. `changes` moves with a change of the setting, a coaching
 * appointment and a reload the stream asks for; a changed offering or plan is the page's own event.
 */
@Injectable()
export class TimetableApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = TimetableServiceDefinition;
  readonly changes = signal(0);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [
      ...[SETTINGS_EVENT, HALF_DAYS_EVENT, ...COACHING_EVENTS].map((e) => events?.of(e).subscribe(bump)),
      events?.snapshots.subscribe(bump),
    ];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }

  get(request: GetTimetableRequest): Promise<GetTimetableResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getTimetable, request));
  }

  async pdf(request: GetTimetableRequest): Promise<ExportFile> {
    return (await firstValueFrom(this.transport.request(this.service, this.service.methods.getTimetablePdf, request)))
      .file!;
  }

  /** The participants of one offering, for staff. */
  async participants(offeringId: string): Promise<TimetableParticipant[]> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.listTimetableParticipants, { offeringId }),
    );
    return answer.participants;
  }

  /** Who is free in each window of a grid, for staff. */
  free(epochId: string, gridId: string): Promise<ListFreeStudentsResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.listFreeStudents, { epochId, gridId }),
    );
  }

  /** Whether students and guardians see the timetable. */
  async families(): Promise<boolean> {
    return (await this.settings()).families;
  }

  /** The two settings of the school: who sees the timetable, and its own name of the *Modulform Blockzeit*. */
  settings(): Promise<GetTimetableSettingsResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getTimetableSettings, {}));
  }

  /** Saves the own name ("" for the built-in one) and returns it as saved. */
  async saveStudyTimeName(idempotencyKey: string, studyTimeName: string): Promise<string> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.saveTimetableSettings, {
        idempotencyKey,
        families: false,
        studyTimeName,
      }),
    );
    return answer.studyTimeName;
  }

  async saveFamilies(idempotencyKey: string, families: boolean): Promise<boolean> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.saveTimetableSettings, { idempotencyKey, families }),
    );
    return answer.families;
  }
}
