import { Injectable, inject } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { CatalogServiceDefinition, GridGradeRule } from '../../../../gen/schulkern/epochs/v1/catalog';

/** The grades that also see a time grid (slice 2D.17; REQ-CUST-ACAD-043): the school admin reads and saves them. */
@Injectable()
export class GridRulesApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = CatalogServiceDefinition;

  /** The rules of a grid with the students each reaches today. */
  async list(gridId: string): Promise<GridGradeRule[]> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.listGridGradeRules, { gridId }),
    );
    return answer.rules;
  }

  /** Saves the whole list of a grid (`opened` is the list the form was opened with); the rules after the save and when the server saved them. */
  async save(
    idempotencyKey: string,
    gridId: string,
    rules: GridGradeRule[],
    opened: readonly GridGradeRule[],
  ): Promise<{ rules: GridGradeRule[]; savedAt: Date | undefined }> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.saveGridGradeRules, {
        idempotencyKey,
        gridId,
        rules,
        opened: { rules: [...opened] },
      }),
    );
    return { rules: answer.rules, savedAt: answer.savedAt };
  }
}
