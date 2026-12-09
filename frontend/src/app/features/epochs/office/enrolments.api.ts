import { Injectable, inject } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  EnrolmentAdminServiceDefinition,
  GetEnrolmentOverviewResponse,
  GetOfferingEnrolmentsResponse,
} from '../../../../gen/schulkern/epochs/v1/enrolments';

/** The office's view of the enrolments (EnrolmentAdminService, slice 2B.6; boards Enrolments, OfferingDetail). */
@Injectable()
export class EnrolmentsApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = EnrolmentAdminServiceDefinition;

  overview(epochId: string): Promise<GetEnrolmentOverviewResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getEnrolmentOverview, { epochId }));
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
}
