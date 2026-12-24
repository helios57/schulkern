import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { Subject, firstValueFrom, toArray } from 'rxjs';
import { ExportFile } from '../../../../gen/schulkern/epochs/v1/exports';
import {
  PlanOverviewChild,
  PlanOverviewChoice,
  PlanOverviewHead,
  PlanOverviewServiceDefinition,
} from '../../../../gen/schulkern/epochs/v1/plan_overview';
import { LISTS_EVENT } from '../../../core/lists/lists.api';
import { PEOPLE_EVENT } from '../../../core/people/people.api';
import { officeView } from '../../../core/people/office';
import { EventStream, HALF_DAYS_EVENT } from '../../../core/rpc/events';
import { SETTINGS_CHANGED, SessionStore } from '../../../core/rpc/session.store';

/** The event of one child's plan, and of an offering that somebody may hold. */
const PLAN_EVENT = 'schulkern.epochs.v1.PlanChanged';
const OFFERING_EVENT = 'schulkern.epochs.v1.OfferingChanged';

/** What may change every week, who the children are (LISTS_EVENT), who is a child's coach, or which levels have the overview. */
const EVENTS = [
  LISTS_EVENT,
  'schulkern.epochs.v1.CoachingAppointmentChanged',
  'schulkern.epochs.v1.CoachingSettingsChanged',
  'schulkern.epochs.v1.PlanOverviewLevelsChanged',
  HALF_DAYS_EVENT,
  SETTINGS_CHANGED,
];

/** The children of the choice with their weeks, and what can be chosen. */
export interface PlanOverview {
  readonly head: PlanOverviewHead;
  readonly children: readonly PlanOverviewChild[];
}

/**
 * PlanOverviewService (issue 457). `changes` moves with everything that may change the whole page, and when the stream starts anew; `plans` names the
 * child whose plan changed, `offerings` the offering: in an enrolment window they come by the dozen, and most are about children who are not shown.
 */
@Injectable()
export class PlanOverviewApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = PlanOverviewServiceDefinition;
  readonly changes = signal(0);
  readonly plans = new Subject<string>();
  readonly offerings = new Subject<string>();

  constructor() {
    const events = inject(EventStream, { optional: true });
    const session = inject(SessionStore, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [
      ...EVENTS.map((e) => events?.of(e).subscribe(bump)),
      events?.snapshots.subscribe(bump),
      events?.of(PLAN_EVENT).subscribe((e) => this.plans.next(e.entityId)),
      events?.of(OFFERING_EVENT).subscribe((e) => this.offerings.next(e.entityId)),
      // A teacher hears of a deputy so. The office gets it with every plan too, and everything about the children with LISTS_EVENT.
      events?.of(PEOPLE_EVENT).subscribe(() => {
        if (!session || !officeView(session.view())) bump();
      }),
    ];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }

  /** The overview of an epoch ('' for the current one); without a choice what she chose last. With IDs only these children of it. */
  async read(
    epochId: string,
    choice: PlanOverviewChoice | undefined,
    studentIds: string[] = [],
  ): Promise<PlanOverview> {
    const pieces = await firstValueFrom(
      this.transport
        .request(this.service, this.service.methods.getPlanOverview, { epochId, choice, studentIds })
        .pipe(toArray()),
    );
    return { head: PlanOverviewHead.fromPartial(pieces[0]?.head ?? {}), children: pieces.flatMap((p) => p.children) };
  }

  async keep(choice: PlanOverviewChoice): Promise<void> {
    await firstValueFrom(
      this.transport.request(this.service, this.service.methods.savePlanOverviewChoice, {
        idempotencyKey: crypto.randomUUID(),
        choice,
      }),
    );
  }

  /** The week plans of the children in one PDF, in their order. */
  async pdf(epochId: string, studentIds: string[]): Promise<ExportFile> {
    const pieces = await firstValueFrom(
      this.transport
        .request(this.service, this.service.methods.exportWeekPlans, { epochId, studentIds })
        .pipe(toArray()),
    );
    const files = pieces.map((p) => p.file!);
    const data = new Uint8Array(files.reduce((n, f) => n + f.data.length, 0));
    let at = 0;
    for (const f of files) {
      data.set(f.data, at);
      at += f.data.length;
    }
    return { ...files[0]!, data };
  }
}
