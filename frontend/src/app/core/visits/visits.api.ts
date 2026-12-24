import { Injectable } from '@angular/core';
import { firstValueFrom } from 'rxjs';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { ListVisitsResponse, Visit, VisitKind, VisitServiceDefinition } from '../../../gen/schulkern/core/v1/visits';
import { LiveApi } from '../rpc/live-api';
import { SETTINGS_CHANGED } from '../rpc/session.store';
import { ONSITE_EVENT } from '../staff/staff.api';

/** The announced visits (VisitService, slice 7B.8; board Visits). */
@Injectable()
export class VisitsApi extends LiveApi {
  private readonly service = VisitServiceDefinition;

  constructor() {
    super(ONSITE_EVENT, SETTINGS_CHANGED);
  }

  /** The visits, and with a day whether there is no school on it. */
  list(day?: LocalDate): Promise<ListVisitsResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.listVisits, { day }));
  }

  async save(idempotencyKey: string, visit: Visit): Promise<void> {
    await firstValueFrom(
      this.transport.request(this.service, this.service.methods.saveVisit, { idempotencyKey, visit }),
    );
  }

  async cancel(idempotencyKey: string, visitId: string, expectedVersion: bigint): Promise<void> {
    const request = { idempotencyKey, visitId, expectedVersion };
    await firstValueFrom(this.transport.request(this.service, this.service.methods.cancelVisit, request));
  }

  async saveSettings(
    idempotencyKey: string,
    settings: { expectedVersion: bigint; kinds: VisitKind[]; remindAt: string },
  ): Promise<void> {
    const request = { idempotencyKey, ...settings };
    await firstValueFrom(this.transport.request(this.service, this.service.methods.saveVisitSettings, request));
  }
}
