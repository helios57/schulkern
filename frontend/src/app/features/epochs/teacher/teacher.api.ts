import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  GetTeacherOfferingResponse,
  GetTeacherWeekResponse,
  TeacherServiceDefinition,
} from '../../../../gen/schulkern/epochs/v1/teacher';
import { EventStream } from '../../../core/rpc/events';
import { SETTINGS_CHANGED } from '../../../core/rpc/session.store';

/** The live event of an offering (released offerings reach everyone, scope school). */
const OFFERING_EVENT = 'schulkern.epochs.v1.OfferingChanged';
/** The live event of a plan or an enrolment that changed (scope: the circle, the offering's teachers, the office). */
const PLAN_EVENT = 'schulkern.epochs.v1.PlanChanged';

/**
 * The TeacherService (slice 2C.2; boards TeacherWeek and TeacherModule): the teacher's week and one of her
 * offerings. `changes` moves with every plan, offering or settings event and every reload the stream asks
 * for, so the pages load again ("live").
 */
@Injectable()
export class TeacherApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = TeacherServiceDefinition;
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

  week(epochId = ''): Promise<GetTeacherWeekResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getTeacherWeek, { epochId }));
  }

  offering(offeringId: string): Promise<GetTeacherOfferingResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.getTeacherOffering, { offeringId }),
    );
  }
}
