import { Injectable } from '@angular/core';
import { firstValueFrom } from 'rxjs';
import {
  CareOffer,
  CareOfferServiceDefinition,
  ListCareOffersResponse,
  RemoveCareOfferResponse,
  SaveCareOfferResponse,
} from '../../../gen/schulkern/care/v1/offers';
import { LiveApi } from '../../core/rpc/live-api';

/** The groups of the care (CareOfferService, slice 6C.0; board CareOffers). */
@Injectable()
export class CareApi extends LiveApi {
  private readonly service = CareOfferServiceDefinition;

  constructor() {
    super('schulkern.care.v1.CareOffersChanged');
  }

  offers(): Promise<ListCareOffersResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.listCareOffers, {}));
  }

  save(idempotencyKey: string, offer: CareOffer): Promise<SaveCareOfferResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.saveCareOffer, { idempotencyKey, offer }),
    );
  }

  remove(idempotencyKey: string, offer: CareOffer): Promise<RemoveCareOfferResponse> {
    const request = { idempotencyKey, offerId: offer.id, version: offer.version };
    return firstValueFrom(this.transport.request(this.service, this.service.methods.removeCareOffer, request));
  }
}
