import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { OverrideRequest, OverrideServiceDefinition } from '../../../gen/schulkern/core/v1/override';
import { EventStream } from '../rpc/events';
import { ABSENCES_EVENT } from '../shell/daily';

/** The live event of a request that was made or decided (scopes: the owners, the office, the requester). */
export const REQUESTS_EVENT = 'schulkern.core.v1.OverrideRequestsChanged';

/** Which requests a list shows: open or decided, of one student or one offering. */
export interface RequestFilter {
  decided?: boolean;
  studentId?: string;
  targetId?: string;
}

/**
 * The requests to the owners of soft rules (OverrideService, slice 2D.4): the lists of the school admin, the coach
 * and the offering's teachers load them. `changes` moves with every request event and every reload the stream asks
 * for, so the lists follow live; it also moves with the absences, because a request about one says on which days the
 * child is absent already.
 */
@Injectable()
export class RequestsApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = OverrideServiceDefinition;
  readonly changes = signal(0);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [
      events?.of(REQUESTS_EVENT).subscribe(bump),
      events?.of(ABSENCES_EVENT).subscribe(bump),
      events?.snapshots.subscribe(bump),
    ];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }

  async list(filter: RequestFilter = {}): Promise<OverrideRequest[]> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.listOverrideRequests, {
        decided: filter.decided ?? false,
        studentId: filter.studentId ?? '',
        targetId: filter.targetId ?? '',
      }),
    );
    return answer.requests;
  }

  async decide(
    idempotencyKey: string,
    requestId: string,
    approve: boolean,
    reason: string,
  ): Promise<OverrideRequest | undefined> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.decideOverrideRequest, {
        idempotencyKey,
        requestId,
        approve,
        reason,
      }),
    );
    return answer.request;
  }
}
