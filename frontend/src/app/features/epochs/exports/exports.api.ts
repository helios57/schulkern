import { Injectable, inject } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  ExportFile,
  ExportFormat,
  ExportServiceDefinition,
  GetExportsResponse,
} from '../../../../gen/schulkern/epochs/v1/exports';

/**
 * The exports of the epochs feature (ExportService, slice 2E.1; boards TeacherModule, OfferingDetail, Exports): the
 * participant list of an offering as CSV or PDF, the enrolments of an epoch as CSV and the history of the downloads.
 */
@Injectable()
export class ExportsApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = ExportServiceDefinition;

  /** The screen *Exporte*; an empty epoch ID is the epoch being planned. */
  list(epochId = ''): Promise<GetExportsResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getExports, { epochId }));
  }

  async participants(offeringId: string, format: ExportFormat): Promise<ExportFile> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.exportParticipants, { offeringId, format }),
    );
    return answer.file!;
  }

  /** The control sheet (*Kontrollblatt*) of an offering as an A4 PDF (slice 2E.5). */
  async controlSheet(offeringId: string): Promise<ExportFile> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.exportControlSheet, { offeringId }),
    );
    return answer.file!;
  }

  async enrolments(epochId: string, overrideReason = ''): Promise<ExportFile> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.exportEnrolments, { epochId, overrideReason }),
    );
    return answer.file!;
  }
}
