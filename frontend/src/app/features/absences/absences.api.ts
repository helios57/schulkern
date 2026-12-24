import { Injectable } from '@angular/core';
import { firstValueFrom } from 'rxjs';
import {
  AbsenceDays,
  AbsenceServiceDefinition,
  CancelAbsenceRequest,
  CancelAbsenceResponse,
  ChangeAbsenceRequest,
  ChangeAbsenceResponse,
  GetFamilyAbsencesResponse,
  ListAbsencesResponse,
  PreviewAbsenceResponse,
  ReportAbsenceRequest,
  ReportAbsenceResponse,
  TakeBackReportRequest,
  TakeBackReportResponse,
} from '../../../gen/schulkern/absences/v1/absences';
import { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { REQUESTS_EVENT } from '../../core/requests/requests.api';
import { LiveApi } from '../../core/rpc/live-api';
import { ABSENCES_EVENT } from '../../core/shell/daily';

/** The absences (AbsenceService, slices 6C.1 and 6C.2; boards AbsenceReport, Absences). */
@Injectable()
export class AbsencesApi extends LiveApi {
  private readonly service = AbsenceServiceDefinition;

  constructor() {
    super(ABSENCES_EVENT, REQUESTS_EVENT);
  }

  family(): Promise<GetFamilyAbsencesResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getFamilyAbsences, {}));
  }

  preview(studentId: string, days: AbsenceDays): Promise<PreviewAbsenceResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.previewAbsence, { studentId, days }),
    );
  }

  report(request: ReportAbsenceRequest): Promise<ReportAbsenceResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.reportAbsence, request));
  }

  change(request: ChangeAbsenceRequest): Promise<ChangeAbsenceResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.changeAbsence, request));
  }

  cancel(request: CancelAbsenceRequest): Promise<CancelAbsenceResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.cancelAbsence, request));
  }

  takeBack(request: TakeBackReportRequest): Promise<TakeBackReportResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.takeBackReport, request));
  }

  list(day: LocalDate | undefined, classId: string): Promise<ListAbsencesResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.listAbsences, { day, classId }));
  }
}
