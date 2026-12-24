import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom, toArray } from 'rxjs';
import { ExportFile } from '../../../../gen/schulkern/epochs/v1/exports';
import {
  PlanOverviewChild,
  PlanOverviewChoice,
  PlanOverviewHead,
  PlanOverviewServiceDefinition,
} from '../../../../gen/schulkern/epochs/v1/plan_overview';
import { PEOPLE_EVENT } from '../../../core/people/people.api';
import { EventStream, HALF_DAYS_EVENT } from '../../../core/rpc/events';
import { SETTINGS_CHANGED } from '../../../core/rpc/session.store';

/** What changes a week, who is a child's coach, or which levels have the overview. */
const EVENTS = [
  'schulkern.epochs.v1.PlanChanged',
  'schulkern.epochs.v1.OfferingChanged',
  'schulkern.epochs.v1.CoachingAppointmentChanged',
  'schulkern.epochs.v1.CoachingSettingsChanged',
  'schulkern.epochs.v1.PlanOverviewLevelsChanged',
  HALF_DAYS_EVENT,
  PEOPLE_EVENT,
  SETTINGS_CHANGED,
];

/** The children of the choice with their weeks, and what can be chosen. */
export interface PlanOverview {
  readonly head: PlanOverviewHead;
  readonly children: readonly PlanOverviewChild[];
}

/** PlanOverviewService (issue 457). `changes` moves with everything that changes a week, and when the stream starts anew. */
@Injectable()
export class PlanOverviewApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = PlanOverviewServiceDefinition;
  readonly changes = signal(0);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [...EVENTS.map((e) => events?.of(e).subscribe(bump)), events?.snapshots.subscribe(bump)];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }

  /** The overview of an epoch ('' for the current one); without a choice what she chose last. */
  async read(epochId: string, choice: PlanOverviewChoice | undefined): Promise<PlanOverview> {
    const pieces = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.getPlanOverview, { epochId, choice }).pipe(toArray()),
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
