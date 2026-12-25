import { ListSearch, LocalDate } from '../../../../gen/schulkern/common/v1/types';
import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  CoachServiceDefinition,
  GetCoacheePlanResponse,
  ListCoacheesResponse,
} from '../../../../gen/schulkern/epochs/v1/coach';
import { ExportFile } from '../../../../gen/schulkern/epochs/v1/exports';
import { Plan, PlanServiceDefinition, WithdrawResponse } from '../../../../gen/schulkern/epochs/v1/plans';
import { TeacherServiceDefinition } from '../../../../gen/schulkern/epochs/v1/teacher';
import { EventStream, HALF_DAYS_EVENT } from '../../../core/rpc/events';
import { SETTINGS_CHANGED } from '../../../core/rpc/session.store';

/** The live event of an offering (released offerings reach everyone, scope school). */
const OFFERING_EVENT = 'schulkern.epochs.v1.OfferingChanged';
/** The live event of a change of the Arten of a grid (scope school; slice 2D.11). */
const TYPES_EVENT = 'schulkern.epochs.v1.OfferingTypesChanged';
/** The live event of a change of the bands of a level (scope school; slice 2D.25): the coach's choice follows. */
const BANDS_EVENT = 'schulkern.epochs.v1.LevelBandsChanged';
/** The live events of a coaching appointment and of the coaching settings of a grid (slice 2F.9e): *Coaching nicht eingetragen* follows. */
const COACHING_EVENT = 'schulkern.epochs.v1.CoachingAppointmentChanged';
const COACHING_SETTINGS_EVENT = 'schulkern.epochs.v1.CoachingSettingsChanged';
/** The live event of a plan that changed (scopes: the circle, the office and every teacher). */
const PLAN_EVENT = 'schulkern.epochs.v1.PlanChanged';
/** The live event of a change to the people, here a coach's deputy appointed, changed or removed (scopes: the office, the
 * deputy and the coach; slice 2D.19): *In Stellvertretung für …* follows. */
export const PEOPLE_EVENT = 'schulkern.core.v1.PeopleChanged';

/**
 * The CoachService (slice 2C.1; board CoachPlans): the coachees with their plans, one plan as a week, and
 * the coach's decisions; and the read-only plan of any student for every teacher (TeacherService, slice 2D.9).
 * `changes` moves with every plan or offering event, change of the school's settings and reload the stream asks
 * for, so the list and the open plan load again ("live").
 */
@Injectable()
export class CoachApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = CoachServiceDefinition;
  private readonly teacher = TeacherServiceDefinition;
  private readonly plans = PlanServiceDefinition;
  readonly changes = signal(0);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [
      events?.of(OFFERING_EVENT).subscribe(bump),
      events?.of(PLAN_EVENT).subscribe(bump),
      events?.of(HALF_DAYS_EVENT).subscribe(bump),
      events?.of(COACHING_EVENT).subscribe(bump),
      events?.of(COACHING_SETTINGS_EVENT).subscribe(bump),
      events?.of(PEOPLE_EVENT).subscribe(bump),
      events?.of(TYPES_EVENT).subscribe(bump),
      events?.of(BANDS_EVENT).subscribe(bump),
      events?.of(SETTINGS_CHANGED).subscribe(bump),
      events?.snapshots.subscribe(bump),
    ];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }

  list(epochId = ''): Promise<ListCoacheesResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.listCoachees, { epochId }));
  }

  /** The week overview of the caller's coachees for an epoch as an A4 PDF (slice 2E.5). */
  async weekOverviewPdf(epochId: string, coachUserId = '', search?: ListSearch): Promise<ExportFile> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.getWeekOverviewPdf, {
        coachUserId,
        epochId,
        search,
      }),
    );
    return answer.file!;
  }

  /** The week plan of one coachee as an A4 PDF (slice 2E.5). */
  async weekPlanPdf(studentId: string, epochId: string, week?: LocalDate): Promise<ExportFile> {
    const answer = await firstValueFrom(
      this.transport.request(this.plans, this.plans.methods.getWeekPlanPdf, { studentId, epochId, week }),
    );
    return answer.file!;
  }

  plan(studentId: string, epochId = ''): Promise<GetCoacheePlanResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.getCoacheePlan, { studentId, epochId }),
    );
  }

  /** The plan of any student as her coach sees it, read-only (every teacher, slice 2D.9). */
  async readPlan(studentId: string, epochId = ''): Promise<GetCoacheePlanResponse | undefined> {
    const answer = await firstValueFrom(
      this.transport.request(this.teacher, this.teacher.methods.getStudentWeekPlan, { studentId, epochId }),
    );
    return answer.plan?.view;
  }

  async confirm(
    idempotencyKey: string,
    studentId: string,
    epochId: string,
    overrideReason: string,
    note = '',
  ): Promise<Plan | undefined> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.confirmPlan, {
        idempotencyKey,
        studentId,
        epochId,
        overrideReason,
        note,
      }),
    );
    return answer.plan;
  }

  async returnPlan(
    idempotencyKey: string,
    studentId: string,
    epochId: string,
    note: string,
  ): Promise<Plan | undefined> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.returnPlan, {
        idempotencyKey,
        studentId,
        epochId,
        note,
      }),
    );
    return answer.plan;
  }

  async setBand(idempotencyKey: string, studentId: string, epochId: string, band: number): Promise<Plan | undefined> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.setTargetBand, {
        idempotencyKey,
        studentId,
        epochId,
        band,
        target: undefined,
      }),
    );
    return answer.plan;
  }

  /** An individual target (*Eigene Vorgabe*) in tenths of a WS instead of a band (slice 2D.25). */
  async setTarget(
    idempotencyKey: string,
    studentId: string,
    epochId: string,
    fromTenths: number,
    toTenths: number,
  ): Promise<Plan | undefined> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.setTargetBand, {
        idempotencyKey,
        studentId,
        epochId,
        band: 0,
        target: { fromTenths, toTenths },
      }),
    );
    return answer.plan;
  }

  /** *Definitiv einschreiben* on a trial (slice 2F.8; REQ-CUST-ACAD-021): the normal rules run, the plan keeps its state. */
  async convertTrial(idempotencyKey: string, studentId: string, enrolmentId: string): Promise<void> {
    await firstValueFrom(
      this.transport.request(this.plans, this.plans.methods.convertTrial, {
        idempotencyKey,
        studentId,
        enrolmentId,
        alternativeOfferingId: '',
      }),
    );
  }

  /** *Ausschreiben*: removes an enrolment; the answer lists the warning WORKLOAD_LOW with the new total when the coach's removal left
   * the plan below the minimum (a hint: the enrolment is gone). */
  withdraw(idempotencyKey: string, studentId: string, enrolmentId: string): Promise<WithdrawResponse> {
    return firstValueFrom(
      this.transport.request(this.plans, this.plans.methods.withdraw, {
        idempotencyKey,
        studentId,
        enrolmentId,
        sendRequest: false,
        requestReason: '',
        overrideReason: '',
      }),
    );
  }
}
