import { Injectable, inject } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  EnrolmentAdminServiceDefinition,
  GetEnrolmentOverviewResponse,
  EnrolStudentsResponse,
  GetOfferingEnrolmentsResponse,
  PlanReminder,
} from '../../../../gen/schulkern/epochs/v1/enrolments';

/** The office's view of the enrolments (EnrolmentAdminService, slice 2B.6; boards Enrolments, OfferingDetail). */
@Injectable()
export class EnrolmentsApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = EnrolmentAdminServiceDefinition;

  overview(epochId: string): Promise<GetEnrolmentOverviewResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getEnrolmentOverview, { epochId }));
  }

  /** Erinnerung: the students without a plan or with a draft, their guardians and the coaches with submitted plans. */
  async remind(idempotencyKey: string, epochId: string): Promise<PlanReminder | undefined> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.sendPlanReminder, { idempotencyKey, epochId }),
    );
    return answer.reminder;
  }

  roster(offeringId: string): Promise<GetOfferingEnrolmentsResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.getOfferingEnrolments, { offeringId }),
    );
  }

  async enrolOverMaximum(
    idempotencyKey: string,
    offeringId: string,
    studentId: string,
    reason: string,
  ): Promise<GetOfferingEnrolmentsResponse | undefined> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.enrolOverMaximum, {
        idempotencyKey,
        offeringId,
        studentId,
        reason,
        sendRequest: false,
      }),
    );
    return answer.offering;
  }

  /** Moves a confirmed student into another group or an offering of the same window (slice 2D.3, UJ-17.S37). */
  async move(
    idempotencyKey: string,
    offeringId: string,
    studentId: string,
    targetOfferingId: string,
    reason: string,
    message: string,
  ): Promise<GetOfferingEnrolmentsResponse | undefined> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.moveEnrolment, {
        idempotencyKey,
        offeringId,
        studentId,
        targetOfferingId,
        reason,
        message,
      }),
    );
    return answer.offering;
  }

  async addToWaitlist(
    idempotencyKey: string,
    offeringId: string,
    studentId: string,
  ): Promise<GetOfferingEnrolmentsResponse | undefined> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.addToWaitlist, {
        idempotencyKey,
        offeringId,
        studentId,
      }),
    );
    return answer.offering;
  }

  /**
   * Several students in one offering with one reason (slice 2D.5, UJ-17.S57, S66, E37); `preview` only reads the warnings of
   * each and writes nothing.
   */
  enrolStudents(
    idempotencyKey: string,
    offeringId: string,
    studentIds: readonly string[],
    overrideReason: string,
    preview: boolean,
  ): Promise<EnrolStudentsResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.enrolStudents, {
        idempotencyKey,
        offeringId,
        studentIds: [...studentIds],
        overrideReason,
        preview,
      }),
    );
  }
}
