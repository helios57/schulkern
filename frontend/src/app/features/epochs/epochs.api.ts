import { Injectable, inject } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  CatalogServiceDefinition,
  CopyEpochOfferingsResponse,
  ListEpochOfferingsResponse,
  ListEpochsResponse,
  SaveEpochRequest,
  SaveEpochResponse,
} from '../../../gen/schulkern/epochs/v1/catalog';

/**
 * The epochs feature's CatalogService for the office: the epochs of the year (slice 2A.1), the
 * offerings of an epoch and the copy of an epoch's offerings (slice 2A.7).
 */
@Injectable()
export class EpochsApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = CatalogServiceDefinition;

  listEpochs(): Promise<ListEpochsResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.listEpochs, {}));
  }

  saveEpoch(request: SaveEpochRequest): Promise<SaveEpochResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.saveEpoch, request));
  }

  /** The epochs of the year and the offerings of one ("" for the one offered in next). */
  listEpochOfferings(epochId: string): Promise<ListEpochOfferingsResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.listEpochOfferings, { epochId }));
  }

  /** Copies the offerings of one epoch into another as drafts. */
  copyEpochOfferings(
    idempotencyKey: string,
    sourceEpochId: string,
    targetEpochId: string,
  ): Promise<CopyEpochOfferingsResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.copyEpochOfferings, {
        idempotencyKey,
        sourceEpochId,
        targetEpochId,
      }),
    );
  }
}
