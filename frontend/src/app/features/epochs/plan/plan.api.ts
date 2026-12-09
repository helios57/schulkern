import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  EnrolResponse,
  GetPlanResponse,
  GetWeekGridResponse,
  PlanServiceDefinition,
  WithdrawResponse,
} from '../../../../gen/schulkern/epochs/v1/plans';
import { EventStream } from '../../../core/rpc/events';
import { SETTINGS_CHANGED } from '../../../core/rpc/session.store';

/** The live event of an offering (released offerings reach everyone, scope school). */
const OFFERING_EVENT = 'schulkern.epochs.v1.OfferingChanged';

/**
 * The PlanService (slice 2B.1): the week grid, the plan and the picks of a student. `changes` moves
 * with every OfferingChanged event, every change of the school settings (a time window) and every reload
 * the stream asks for, so the planner loads the grid again ("live").
 */
@Injectable()
export class PlanApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = PlanServiceDefinition;
  readonly changes = signal(0);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const live = events?.of(OFFERING_EVENT).subscribe(bump);
    const settings = events?.of(SETTINGS_CHANGED).subscribe(bump);
    const snapshots = events?.snapshots.subscribe(bump);
    inject(DestroyRef).onDestroy(() => {
      live?.unsubscribe();
      settings?.unsubscribe();
      snapshots?.unsubscribe();
    });
  }

  grid(): Promise<GetWeekGridResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.getWeekGrid, { studentId: '', epochId: '' }),
    );
  }

  plan(epochId: string): Promise<GetPlanResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.getPlan, { studentId: '', epochId }),
    );
  }

  enrol(idempotencyKey: string, offeringId: string, replaceEnrolmentId: string): Promise<EnrolResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.enrol, {
        idempotencyKey,
        studentId: '',
        offeringId,
        replaceEnrolmentId,
      }),
    );
  }

  withdraw(idempotencyKey: string, enrolmentId: string): Promise<WithdrawResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.withdraw, {
        idempotencyKey,
        studentId: '',
        enrolmentId,
      }),
    );
  }
}
