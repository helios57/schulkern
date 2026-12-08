import { Injectable, inject } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  CatalogServiceDefinition,
  ListEpochsResponse,
  SaveEpochRequest,
  SaveEpochResponse,
} from '../../../gen/schulkern/epochs/v1/catalog';

/** The epochs feature's CatalogService (slice 2A.1: the epochs of the year). */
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
}
