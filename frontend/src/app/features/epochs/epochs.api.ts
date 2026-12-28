import { Injectable, inject } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import {
  CatalogServiceDefinition,
  CopyEpochOfferingsResponse,
  ListEpochOfferingsResponse,
  ListEpochsResponse,
  SaveEpochRequest,
  SaveEpochResponse,
  SetCatalogScopeResponse,
  SetYearPlanningDateResponse,
} from '../../../gen/schulkern/epochs/v1/catalog';

/**
 * The epochs feature's CatalogService for the office: the epochs of the year (slice 2A.1), the
 * offerings of an epoch and the copy of an epoch's offerings (slice 2A.7).
 */
@Injectable()
export class EpochsApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = CatalogServiceDefinition;

  /** The epochs of a school year: the one that holds today, or the one named (slice 2D.26). */
  listEpochs(yearId = ''): Promise<ListEpochsResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.listEpochs, { yearId }));
  }

  saveEpoch(request: SaveEpochRequest): Promise<SaveEpochResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.saveEpoch, request));
  }

  /** Sets, moves or (without a date) clears the date *Einschreibung für das ganze Schuljahr ab* (slice 2D.21). */
  setYearPlanningDate(idempotencyKey: string, yearId: string, date?: LocalDate): Promise<SetYearPlanningDateResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.setYearPlanningDate, { idempotencyKey, yearId, date }),
    );
  }

  /**
   * The epochs of the year and every offering of one ("" for the one offered in next) the caller sees, with the grids her level and site
   * stand for: the page opens on them, and its search finds the others too (issue 428).
   */
  listEpochOfferings(epochId: string): Promise<ListEpochOfferingsResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.listEpochOfferings, { epochId, applyScope: false }),
    );
  }

  /** Saves the level and site that the module list and the offerings are narrowed to ("" for all; slice 2E.8). */
  setCatalogScope(idempotencyKey: string, levelId: string, siteId: string): Promise<SetCatalogScopeResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.setCatalogScope, { idempotencyKey, levelId, siteId }),
    );
  }

  /** Copies the offerings of one epoch into another as drafts, on demand with the children enrolled there (issue 559). */
  copyEpochOfferings(
    idempotencyKey: string,
    sourceEpochId: string,
    targetEpochId: string,
    withEnrolments = false,
  ): Promise<CopyEpochOfferingsResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.copyEpochOfferings, {
        idempotencyKey,
        sourceEpochId,
        targetEpochId,
        withEnrolments,
      }),
    );
  }
}
