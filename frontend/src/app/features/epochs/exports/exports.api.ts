import { Injectable, inject } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { ExportFile, ExportServiceDefinition } from '../../../../gen/schulkern/epochs/v1/exports';

/** The files of ExportService (boards TeacherModule, OfferingDetail). */
@Injectable()
export class ExportsApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = ExportServiceDefinition;

  /** The control sheet (*Kontrollblatt*) of an offering as an A4 PDF (slice 2E.5). */
  async controlSheet(offeringId: string): Promise<ExportFile> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.exportControlSheet, { offeringId }),
    );
    return answer.file!;
  }
}
