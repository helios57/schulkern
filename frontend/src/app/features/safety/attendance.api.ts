import { Injectable } from '@angular/core';
import { firstValueFrom, toArray } from 'rxjs';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import {
  AttendanceServiceDefinition,
  GetAttendanceRequest,
  GetAttendanceResponse,
} from '../../../gen/schulkern/safety/v1/attendance';
import { LISTS_EVENT, pdfOf } from '../../core/lists/lists.api';
import { LiveApi } from '../../core/rpc/live-api';
import { SETTINGS_CHANGED } from '../../core/rpc/session.store';
import { ONSITE_EVENT } from '../../core/staff/staff.api';

/** Who is there (AttendanceService, slice 7B.3; board AttendanceList). An absence, a plan, a visit and changed half-days all come as one event. */
@Injectable()
export class AttendanceApi extends LiveApi {
  private readonly service = AttendanceServiceDefinition;

  constructor() {
    super(ONSITE_EVENT, LISTS_EVENT, SETTINGS_CHANGED);
  }

  get(request: GetAttendanceRequest): Promise<GetAttendanceResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getAttendance, request));
  }

  /** The week of a site for the emergency folder. */
  async week(week: LocalDate, siteId: string): Promise<ReturnType<typeof pdfOf>> {
    return pdfOf(
      await firstValueFrom(
        this.transport
          .request(this.service, this.service.methods.exportAttendanceWeek, { week, siteId })
          .pipe(toArray()),
      ),
    );
  }
}
