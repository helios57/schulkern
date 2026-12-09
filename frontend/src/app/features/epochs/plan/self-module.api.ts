import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  GetSelfModuleResponse,
  SelfModule,
  SelfModuleFields,
  SelfModuleServiceDefinition,
} from '../../../../gen/schulkern/epochs/v1/self_modules';
import { EventStream } from '../../../core/rpc/events';
import { SETTINGS_CHANGED } from '../../../core/rpc/session.store';

/** The live event of a plan, which also carries a self module that was proposed, sent back or approved. */
const PLAN_EVENT = 'schulkern.epochs.v1.PlanChanged';

/**
 * The SelfModuleService (slice 2D.1; boards SelfModule and SelfModuleReview): one self module, the proposal,
 * the revision and the coach's decision. `changes` moves with every plan event, every change of the settings
 * (a time window) and every reload the stream asks for, so the pages load again ("live").
 */
@Injectable()
export class SelfModuleApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = SelfModuleServiceDefinition;
  readonly changes = signal(0);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [
      events?.of(PLAN_EVENT).subscribe(bump),
      events?.of(SETTINGS_CHANGED).subscribe(bump),
      events?.snapshots.subscribe(bump),
    ];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }

  get(id: string): Promise<GetSelfModuleResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getSelfModule, { id }));
  }

  /** Proposes a self module for the student ("" for the caller's own) in the epoch ("" for the epoch to plan). */
  async propose(
    idempotencyKey: string,
    studentId: string,
    epochId: string,
    fields: SelfModuleFields,
  ): Promise<SelfModule | undefined> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.proposeSelfModule, {
        idempotencyKey,
        studentId,
        epochId,
        fields,
      }),
    );
    return answer.selfModule;
  }

  async resubmit(idempotencyKey: string, id: string, fields: SelfModuleFields): Promise<SelfModule | undefined> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.resubmitSelfModule, { idempotencyKey, id, fields }),
    );
    return answer.selfModule;
  }

  /** Approves or sends back for a revision (the comment is required then). */
  async decide(idempotencyKey: string, id: string, approve: boolean, comment: string): Promise<SelfModule | undefined> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.decideSelfModule, {
        idempotencyKey,
        id,
        approve,
        comment,
      }),
    );
    return answer.selfModule;
  }
}
