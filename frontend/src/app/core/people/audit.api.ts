import { Injectable, inject } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  GovernanceServiceDefinition,
  ListAuditEntriesRequest,
  ListAuditEntriesResponse,
} from '../../../gen/schulkern/core/v1/governance';
import { AuditEntry } from '../../../gen/schulkern/core/v1/people';

/** The filters of the trail, without the page. */
export type AuditFilter = Omit<ListAuditEntriesRequest, 'pageToken' | 'limit'>;

/** The audit trail (GovernanceService) for the page Protokoll: a page at a time, or every page for the export. */
@Injectable()
export class AuditApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = GovernanceServiceDefinition;

  page(filter: AuditFilter, pageToken = ''): Promise<ListAuditEntriesResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.listAuditEntries, { ...filter, pageToken, limit: 0 }),
    );
  }

  /** Every entry of the filters, page after page: the pages continue behind each other, so none is read twice. */
  async all(filter: AuditFilter): Promise<AuditEntry[]> {
    const out: AuditEntry[] = [];
    let token = '';
    do {
      const page = await this.page(filter, token);
      out.push(...page.entries);
      token = page.nextPageToken;
    } while (token);
    return out;
  }
}
