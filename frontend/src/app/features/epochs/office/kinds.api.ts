import { Injectable, inject } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { CatalogServiceDefinition } from '../../../../gen/schulkern/epochs/v1/catalog';
import { OfferingType } from '../../../../gen/schulkern/epochs/v1/offerings';

/** The kinds (*Arten*) of the time grids (slice 2D.11): every role reads them, the school admin saves and removes. */
@Injectable()
export class KindsApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = CatalogServiceDefinition;

  /** The stored Arten of a grid ("" for every grid), by position. */
  async list(gridId: string): Promise<OfferingType[]> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.listOfferingTypes, { gridId }),
    );
    return answer.types;
  }

  /**
   * Saves the given Arten of a grid (those with an ID change, those without are added); `opened` holds the changed ones as the
   * form was opened with them. The list after the save and when the server saved it.
   */
  async save(
    idempotencyKey: string,
    gridId: string,
    types: Pick<OfferingType, 'id' | 'label' | 'kind' | 'colour' | 'ownText'>[],
    opened: OfferingType[],
  ): Promise<{ types: OfferingType[]; savedAt: Date | undefined }> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.saveOfferingTypes, {
        idempotencyKey,
        gridId,
        types: types.map((t) => ({ ...t, gridId, uses: 0 })),
        opened,
      }),
    );
    return { types: answer.types, savedAt: answer.savedAt };
  }

  /** Removes an Art no offering names; the list after the removal. */
  async remove(idempotencyKey: string, id: string): Promise<OfferingType[]> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.deleteOfferingType, { idempotencyKey, id }),
    );
    return answer.types;
  }
}
