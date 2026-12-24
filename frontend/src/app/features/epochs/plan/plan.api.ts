import { LocalDate } from '../../../../gen/schulkern/common/v1/types';
import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { FamilyServiceDefinition, MyChild, NextHolidays } from '../../../../gen/schulkern/core/v1/family';
import {
  EnrolOverMaximumResponse,
  EnrolmentAdminServiceDefinition,
} from '../../../../gen/schulkern/epochs/v1/enrolments';
import {
  EnrolResponse,
  EnrolSeriesResponse,
  GetOfferingInfoResponse,
  GetPlanResponse,
  GetWeekGridResponse,
  Plan,
  PlanServiceDefinition,
  RemoveEnrolmentsResponse,
  SetAlternativeResponse,
  ConvertTrialResponse,
  SearchOfferingsRequest,
  SearchOfferingsResponse,
  SubmitPlanResponse,
  WithdrawResponse,
} from '../../../../gen/schulkern/epochs/v1/plans';
import { ExportFile } from '../../../../gen/schulkern/epochs/v1/exports';
import { I18n } from '../../../core/i18n/i18n';
import { EventStream, HALF_DAYS_EVENT } from '../../../core/rpc/events';
import { SETTINGS_CHANGED } from '../../../core/rpc/session.store';
import { Undo, removalOver, toldOf } from './plan';
import { CHILDREN_EVENT } from '../../../core/shell/children-event';

/** The live event of an offering (released offerings reach everyone, scope school). */
const OFFERING_EVENT = 'schulkern.epochs.v1.OfferingChanged';
/** The live event of a change of the Arten of a grid (scope school; slice 2D.11). */
const TYPES_EVENT = 'schulkern.epochs.v1.OfferingTypesChanged';
/** The live event of a plan the coach confirmed, returned or gave a new band (scope: the student's circle; slice 2C.1). */
const PLAN_EVENT = 'schulkern.epochs.v1.PlanChanged';
/** The live event of who enrols the students of a level (EnrolmentRuleService, issue 423). */
const RULES_EVENT = 'schulkern.epochs.v1.EnrolmentRulesChanged';
/** The live event of a change of the date of the year planning (scope school; slice 2D.21): the epoch choice and the plan change. */
const YEAR_EVENT = 'schulkern.epochs.v1.YearPlanningChanged';

/** See PlanApi.arrival. */
export interface Arrival {
  readonly studentId: string;
  readonly epochId: string;
  readonly text: string;
  readonly weekday: number;
  readonly undo: Undo | undefined;
}

/**
 * The PlanService (slice 2B.1): the week grid, the plan and the picks of a student. `changes` moves
 * with every OfferingChanged event, every change of the school settings (a time window) and every reload
 * the stream asks for, so the planner loads the grid again ("live").
 */
@Injectable()
export class PlanApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly i18n = inject(I18n);
  private readonly service = PlanServiceDefinition;
  readonly changes = signal(0);
  /**
   * The child a guardian looks at ("" for the caller's own plan, a student's case): every call names it.
   * The children come from the family service once per visit (slice 2B.7; UJ-15.E5).
   */
  readonly child = signal('');
  /**
   * The student staff act for (the coach, the office; slice 2C.3): every call names her like a guardian's
   * child. Empty for the caller's own plan or a guardian's children.
   */
  readonly behalf = signal('');
  readonly children = signal<readonly MyChild[]>([]);
  readonly holidays = signal<NextHolidays | undefined>(undefined);
  private childrenLoaded = false;
  /** The query of the last search list, so the way back from the planner keeps the filters. */
  lastSearch: Record<string, string> = {};
  /**
   * What an offering's page hands to the week plan when it leads there after a replacement was chosen (report 482): what to say, the way
   * back, and where in the week the new one stands. The planner takes it once, for the child and the epoch it is about.
   */
  arrival: Arrival | undefined;
  /** The offering whose page was opened from the search list: the way back scrolls to its card (UJ-15.S26). */
  lastCard = '';

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const live = events?.of(OFFERING_EVENT).subscribe(bump);
    const plans = events?.of(PLAN_EVENT).subscribe(bump);
    const types = events?.of(TYPES_EVENT).subscribe(bump);
    const halfDays = events?.of(HALF_DAYS_EVENT).subscribe(bump);
    const year = events?.of(YEAR_EVENT).subscribe(bump);
    const settings = events?.of(SETTINGS_CHANGED).subscribe(bump);
    const rules = events?.of(RULES_EVENT).subscribe(bump);
    // A guardian's rights or links changed (UJ-17.S54), or the stores must reload: the children are read again and the pages load again.
    const family = () => {
      this.childrenLoaded = false;
      void this.ensureChildren().then(bump);
    };
    const kids = events?.of(CHILDREN_EVENT).subscribe(family);
    const snapshots = events?.snapshots.subscribe(family);
    inject(DestroyRef).onDestroy(() => {
      kids?.unsubscribe();
      live?.unsubscribe();
      plans?.unsubscribe();
      types?.unsubscribe();
      halfDays?.unsubscribe();
      year?.unsubscribe();
      settings?.unsubscribe();
      rules?.unsubscribe();
      snapshots?.unsubscribe();
    });
  }

  /** Acts for a student (a staff member's `?student=`); an empty ID goes back to the caller's own plan. */
  actFor(studentId: string): void {
    if (studentId) {
      this.behalf.set(studentId);
      this.child.set(studentId);
    } else if (this.behalf()) {
      this.behalf.set('');
      this.child.set('');
      this.childrenLoaded = false;
    }
  }

  /** Loads the guardian's children once; a guardian starts with the first one. */
  async ensureChildren(): Promise<void> {
    if (this.childrenLoaded || this.behalf()) return;
    try {
      const answer = await firstValueFrom(
        this.transport.request(FamilyServiceDefinition, FamilyServiceDefinition.methods.listMyChildren, {}),
      );
      this.children.set(answer.children);
      this.holidays.set(answer.holidays);
      // The child on the screen stays unless the link is gone.
      if (!answer.children.some((c) => c.studentId === this.child()))
        this.child.set(answer.children[0]?.studentId ?? '');
      this.childrenLoaded = true;
    } catch (error) {
      console.warn('the children did not load', error);
    }
  }

  /** The grid of an epoch; without one the epoch to plan. */
  async grid(epochId = ''): Promise<GetWeekGridResponse> {
    await this.ensureChildren();
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.getWeekGrid, { studentId: this.child(), epochId }),
    );
  }

  /** The week plan of the student on the screen for an epoch as an A4 PDF (slice 2E.5). */
  async weekPlanPdf(epochId: string, week?: LocalDate): Promise<ExportFile> {
    await this.ensureChildren();
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.getWeekPlanPdf, {
        studentId: this.child(),
        epochId,
        week,
      }),
    );
    return answer.file!;
  }

  /** The module catalogue of an epoch, as the student on the screen sees it, as an A4 PDF (slice 2E.5). */
  async cataloguePdf(epochId: string): Promise<ExportFile> {
    await this.ensureChildren();
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.getCataloguePdf, { studentId: this.child(), epochId }),
    );
    return answer.file!;
  }

  async plan(epochId: string): Promise<GetPlanResponse> {
    await this.ensureChildren();
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.getPlan, { studentId: this.child(), epochId }),
    );
  }

  async search(request: Partial<SearchOfferingsRequest>): Promise<SearchOfferingsResponse> {
    await this.ensureChildren();
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.searchOfferings, {
        studentId: this.child(),
        epochId: '',
        query: '',
        subject: '',
        weekday: 0,
        noFixedTime: false,
        kind: 0,
        onlyFreeWindows: false,
        onlyWithPlaces: false,
        ...request,
      }),
    );
  }

  async offeringInfo(offeringId: string): Promise<GetOfferingInfoResponse> {
    await this.ensureChildren();
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.getOfferingInfo, {
        studentId: this.child(),
        offeringId,
      }),
    );
  }

  enrol(
    idempotencyKey: string,
    offeringId: string,
    replaceEnrolmentId: string,
    studentNote = '',
    alternativeOfferingId = '',
    trial = false,
  ): Promise<EnrolResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.enrol, {
        idempotencyKey,
        studentId: this.child(),
        offeringId,
        replaceEnrolmentId,
        studentNote,
        alternativeOfferingId,
        trial,
      }),
    );
  }

  /** *Für alle Epochen einschreiben*: every offering of the series of the offering from an epoch on (slice 2D.22). */
  enrolSeries(idempotencyKey: string, offeringId: string, fromEpochNumber: number): Promise<EnrolSeriesResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.enrolSeries, {
        idempotencyKey,
        studentId: this.child(),
        offeringId,
        fromEpochNumber,
      }),
    );
  }

  /** *Frei lassen*: removes the enrolments in one step, all or none; a warning (WINDOW_CLOSED, WORKLOAD_LOW) holds all of them back. */
  removeEnrolments(idempotencyKey: string, enrolmentIds: readonly string[]): Promise<RemoveEnrolmentsResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.removeEnrolments, {
        idempotencyKey,
        studentId: this.child(),
        enrolmentIds: [...enrolmentIds],
      }),
    );
  }

  /**
   * *Rückgängig* of a removal or a swap, in one step on the server. `left` says in the toast what did not come back as it was; undefined
   * when all of it did.
   */
  async undo(u: Undo): Promise<{ plan: Plan | undefined; left: Undo | undefined }> {
    const left = (told: readonly string[]) => (told.length > 0 ? { ...u, removal: '', told } : undefined);
    try {
      if (u.took) await this.giveBack(u.took);
      const answer = await firstValueFrom(
        this.transport.request(this.service, this.service.methods.restoreEnrolments, {
          idempotencyKey: crypto.randomUUID(),
          studentId: u.student,
          removalId: u.removal,
        }),
      );
      return { plan: answer.plan, left: left(toldOf(this.i18n, answer.modules)) };
    } catch (error) {
      if (!removalOver(error)) throw error;
      return { plan: undefined, left: left([this.i18n.t('plan.undo.over')]) };
    }
  }

  /** Takes out what was chosen instead; one that is out already (a first try that did not end) is no obstacle. */
  private async giveBack(enrolmentId: string): Promise<void> {
    try {
      await this.withdraw(crypto.randomUUID(), enrolmentId);
    } catch (error) {
      if (!(error instanceof GrpcError && error.code === GrpcStatus.NOT_FOUND)) throw error;
    }
  }

  /** *Regulär einschreiben*: turns the trial into a regular enrolment (the normal rules apply). */
  convertTrial(idempotencyKey: string, enrolmentId: string, alternativeOfferingId = ''): Promise<ConvertTrialResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.convertTrial, {
        idempotencyKey,
        studentId: this.child(),
        enrolmentId,
        alternativeOfferingId,
      }),
    );
  }

  /** Names, changes or clears (empty) the alternative of a REQUESTED enrolment. */
  setAlternative(
    idempotencyKey: string,
    enrolmentId: string,
    alternativeOfferingId: string,
  ): Promise<SetAlternativeResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.setAlternative, {
        idempotencyKey,
        studentId: this.child(),
        enrolmentId,
        alternativeOfferingId,
      }),
    );
  }

  /** *Plan einreichen*: sends the draft to the coach. */
  submit(idempotencyKey: string, epochId: string): Promise<SubmitPlanResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.submitPlan, {
        idempotencyKey,
        studentId: this.child(),
        epochId,
      }),
    );
  }

  /**
   * Removes an enrolment. After the window nothing is removed and the answer lists the warning WINDOW_CLOSED (slice 2D.4;
   * UJ-15.E2); `sendRequest` stores the removal as a request to the coach, `overrideReason` removes it for the coach.
   */
  withdraw(
    idempotencyKey: string,
    enrolmentId: string,
    after: { sendRequest?: boolean; requestReason?: string; overrideReason?: string } = {},
  ): Promise<WithdrawResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.withdraw, {
        idempotencyKey,
        studentId: this.child(),
        enrolmentId,
        sendRequest: after.sendRequest ?? false,
        requestReason: after.requestReason ?? '',
        overrideReason: after.overrideReason ?? '',
      }),
    );
  }

  /**
   * A place over the maximum for the student staff act for (slice 2D.4; UJ-16.S24): the coach sends it to the offering's
   * teachers, the school admin and the offering's teachers enrol at once.
   */
  enrolOverMaximum(idempotencyKey: string, offeringId: string, reason: string): Promise<EnrolOverMaximumResponse> {
    const admin = EnrolmentAdminServiceDefinition;
    return firstValueFrom(
      this.transport.request(admin, admin.methods.enrolOverMaximum, {
        idempotencyKey,
        offeringId,
        studentId: this.behalf(),
        reason,
        sendRequest: true,
      }),
    );
  }
}
