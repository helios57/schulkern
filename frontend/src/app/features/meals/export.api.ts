import { Injectable, inject } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { LocalDate } from '../../../gen/schulkern/common/v1/types';
import {
  ExportMealLinesResponse,
  GetMealExportResponse,
  MealBillingServiceDefinition,
} from '../../../gen/schulkern/meals/v1/billing';

/** The lunch lines for the school's own accounting (MealBillingService, slice 3A.6; board Exports). */
@Injectable()
export class MealExportApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = MealBillingServiceDefinition;

  /** A month's new lines and the history; no month is the newest one with new lines. */
  get(month?: LocalDate): Promise<GetMealExportResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getMealExport, { month }));
  }

  /** Takes the new lines of the month into a file; the same key returns the same file. */
  take(idempotencyKey: string, month: LocalDate, overrideReason: string): Promise<ExportMealLinesResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.exportMealLines, {
        idempotencyKey,
        month,
        overrideReason,
      }),
    );
  }
}
