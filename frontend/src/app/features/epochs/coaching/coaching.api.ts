import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { LocalDate } from '../../../../gen/schulkern/common/v1/types';
import { firstValueFrom } from 'rxjs';
import {
  CoachingAppointment,
  CoachingServiceDefinition,
  ListCoachingAppointmentsResponse,
  SaveCoachingAppointmentResponse,
} from '../../../../gen/schulkern/epochs/v1/coaching';
import { SettingsServiceDefinition, TimeWindow, TimeWindowKind } from '../../../../gen/schulkern/core/v1/settings';
import { windowsOfGrid } from '../../../core/settings/time-windows';
import { EventStream } from '../../../core/rpc/events';
import { SETTINGS_CHANGED } from '../../../core/rpc/session.store';

/** The live event of a changed appointment (scopes: its students, their guardians and the coach; slice 2F.9d). */
const APPOINTMENT_EVENT = 'schulkern.epochs.v1.CoachingAppointmentChanged';
/** The live event of a change of the coaching settings of a grid (scope school; slice 2F.9c): whether a grid takes appointments. */
const SETTINGS_EVENT = 'schulkern.epochs.v1.CoachingSettingsChanged';

/**
 * The coaching appointments (slice 2F.9d; REQ-CUST-ACAD-054; boards CoachPlans, TeacherWeek, MyWeek): the calls of
 * CoachingService. `changes` moves with an appointment event, a change of the coaching settings or the school settings and
 * a reload the stream asks for, so every view that shows appointments loads them again ("live").
 */
@Injectable()
export class CoachingAppointmentsApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = CoachingServiceDefinition;
  readonly changes = signal(0);
  /**
   * Moves only with an appointment or the coaching settings: a page whose week may need, or leave, an extra window for it
   * (REQ-CUST-ACAD-064) loads its week again. The settings of the school and a reload already move the page's own API.
   */
  readonly appointments = signal(0);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const moved = () => {
      this.appointments.update((n) => n + 1);
      bump();
    };
    const subs = [
      events?.of(APPOINTMENT_EVENT).subscribe(moved),
      events?.of(SETTINGS_EVENT).subscribe(moved),
      events?.of(SETTINGS_CHANGED).subscribe(bump),
      events?.snapshots.subscribe(bump),
    ];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }

  /** The appointments of one student, or of one coach, that meet an epoch (empty: the epoch being planned). */
  list(by: { studentId?: string; coachUserId?: string; epochId?: string }): Promise<ListCoachingAppointmentsResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.listCoachingAppointments, {
        studentId: by.studentId ?? '',
        coachUserId: by.coachUserId ?? '',
        epochId: by.epochId ?? '',
      }),
    );
  }

  /** Checks (`checkOnly`) or saves an appointment; with a reason it is saved over its warnings. */
  save(
    idempotencyKey: string,
    appointment: CoachingAppointment,
    opts: { checkOnly?: boolean; overrideReason?: string; fromDay?: LocalDate } = {},
  ): Promise<SaveCoachingAppointmentResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.saveCoachingAppointment, {
        idempotencyKey,
        appointment,
        checkOnly: !!opts.checkOnly,
        overrideReason: opts.overrideReason ?? '',
        fromDay: opts.fromDay,
      }),
    );
  }

  /** The module windows of a grid with their IDs (an appointment names its window by ID), by weekday and position. */
  async windows(gridId: string): Promise<readonly TimeWindow[]> {
    const settings = await firstValueFrom(
      this.transport.request(SettingsServiceDefinition, SettingsServiceDefinition.methods.getSchoolSettings, {}),
    );
    if (!settings.settings) return [];
    return windowsOfGrid(settings.settings, gridId)
      .filter((w) => w.kind === TimeWindowKind.TIME_WINDOW_KIND_MODULE)
      .sort((a, b) => a.weekday - b.weekday || a.position - b.position);
  }

  /** Removes an appointment with all its days, or from a day on (the weeks before stay). */
  async remove(appointmentId: string, idempotencyKey: string, fromDay?: LocalDate): Promise<void> {
    await firstValueFrom(
      this.transport.request(this.service, this.service.methods.deleteCoachingAppointment, {
        appointmentId,
        idempotencyKey,
        fromDay,
      }),
    );
  }
}
