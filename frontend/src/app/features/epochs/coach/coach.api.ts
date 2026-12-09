import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  CoachServiceDefinition,
  GetCoacheePlanResponse,
  ListCoacheesResponse,
} from '../../../../gen/schulkern/epochs/v1/coach';
import { Plan } from '../../../../gen/schulkern/epochs/v1/plans';
import { EventStream } from '../../../core/rpc/events';
import { SETTINGS_CHANGED } from '../../../core/rpc/session.store';

/** The live event of an offering (released offerings reach everyone, scope school). */
const OFFERING_EVENT = 'schulkern.epochs.v1.OfferingChanged';
/** The live event of a plan that was submitted, returned, confirmed or given a new band (scope: the circle, the office). */
const PLAN_EVENT = 'schulkern.epochs.v1.PlanChanged';

/**
 * The CoachService (slice 2C.1; board CoachPlans): the coachees with their plans, one plan as a week, and
 * the coach's decisions. `changes` moves with every plan or offering event, change of the school's settings
 * and reload the stream asks for, so the list and the open plan load again ("live").
 */
@Injectable()
export class CoachApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = CoachServiceDefinition;
  readonly changes = signal(0);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [
      events?.of(OFFERING_EVENT).subscribe(bump),
      events?.of(PLAN_EVENT).subscribe(bump),
      events?.of(SETTINGS_CHANGED).subscribe(bump),
      events?.snapshots.subscribe(bump),
    ];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }

  list(epochId = ''): Promise<ListCoacheesResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.listCoachees, { epochId }));
  }

  plan(studentId: string, epochId = ''): Promise<GetCoacheePlanResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.getCoacheePlan, { studentId, epochId }),
    );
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
      }),
    );
    return answer.plan;
  }
}
