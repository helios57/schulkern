import { Injectable } from '@angular/core';
import { firstValueFrom } from 'rxjs';
import {
  AbsenceDays,
  AbsenceServiceDefinition,
  CancelAbsenceRequest,
  CancelAbsenceResponse,
  ChangeAbsenceRequest,
  ChangeAbsenceResponse,
  GetAbsenceWeekResponse,
  GetFamilyAbsencesResponse,
  ListAbsencesResponse,
  PreviewAbsenceResponse,
  ReportAbsenceRequest,
  ReportAbsenceResponse,
  TakeBackReportRequest,
  TakeBackReportResponse,
} from '../../../gen/schulkern/absences/v1/absences';
import { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { ContactListServiceDefinition, ListKind } from '../../../gen/schulkern/core/v1/lists';
import type { PlaceChoice } from '../../core/lists/place-filter';
import { REQUESTS_EVENT } from '../../core/requests/requests.api';
import { LiveApi } from '../../core/rpc/live-api';
import { ABSENCES_EVENT } from '../../core/shell/daily';
import { ONSITE_EVENT } from '../../core/staff/staff.api';

/** The absences (AbsenceService, slices 6C.1 and 6C.2; boards AbsenceReport, Absences). */
@Injectable()
export class AbsencesApi extends LiveApi {
  private readonly service = AbsenceServiceDefinition;

  constructor() {
    super(ABSENCES_EVENT, REQUESTS_EVENT, ONSITE_EVENT);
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

  /** A week; without a choice the server takes the one that she made last, else her own site and level. */
  week(monday: LocalDate | undefined, choice: PlaceChoice | undefined): Promise<GetAbsenceWeekResponse> {
    const place = choice && { ...choice, chosen: true };
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getAbsenceWeek, { monday, place }));
  }

  /** Keeps the choice of the site and the level for this person. */
  async choose(choice: PlaceChoice): Promise<void> {
    const lists = ContactListServiceDefinition;
    await firstValueFrom(
      this.transport.request(lists, lists.methods.setListScope, {
        idempotencyKey: crypto.randomUUID(),
        list: ListKind.LIST_KIND_ABSENCES,
        ...choice,
      }),
    );
  }
}
