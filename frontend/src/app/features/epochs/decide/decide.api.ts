import { Injectable, inject } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { PendingEnrolment, PlanServiceDefinition } from '../../../../gen/schulkern/epochs/v1/plans';

/**
 * The deciders' calls of PlanService (slice 2C.2; UJ-16.S7, S8, E2, E3): the enrolments waiting for the
 * caller's decision and the decision itself. The pages that show decision cards provide it with their routes.
 */
@Injectable()
export class DecideApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = PlanServiceDefinition;

  /** The enrolments waiting for the caller, of one offering or one student, or all. */
  async pending(epochId = '', offeringId = '', studentId = ''): Promise<PendingEnrolment[]> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.listPendingEnrolments, {
        epochId,
        offeringId,
        studentId,
      }),
    );
    return answer.items;
  }

  /** Accepts or rejects; the answer is the enrolment as decided. */
  async decide(
    idempotencyKey: string,
    enrolmentId: string,
    accept: boolean,
    comment: string,
  ): Promise<PendingEnrolment | undefined> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.decideEnrolment, {
        idempotencyKey,
        enrolmentId,
        accept,
        comment,
      }),
    );
    return answer.decided;
  }
}
