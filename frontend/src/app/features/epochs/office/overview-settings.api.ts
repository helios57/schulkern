import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import type { FormattedText } from '../../../../gen/schulkern/common/v1/types';
import {
  GetOverviewSettingsResponse,
  OverviewSettings,
  ReportServiceDefinition,
  SaveOverviewSettingsResponse,
} from '../../../../gen/schulkern/epochs/v1/reports';
import { EventStream } from '../../../core/rpc/events';
import { SETTINGS_CHANGED } from '../../../core/rpc/session.store';

/** What the school explains about the module overview and asks for a completion (slice 9B.52; REQ-CUST-ACAD-102, -103); `changes` moves when it changed. */
@Injectable()
export class OverviewSettingsApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = ReportServiceDefinition;
  readonly changes = signal(0);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [
      ...['schulkern.epochs.v1.OverviewSettingsChanged', SETTINGS_CHANGED].map((e) => events?.of(e).subscribe(bump)),
      events?.snapshots.subscribe(bump),
    ];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }

  read(): Promise<GetOverviewSettingsResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getOverviewSettings, {}));
  }

  /** How a text would look; undefined for no box. INVALID_ARGUMENT names what is wrong ("placeholder:Kanton"). */
  preview(settings: OverviewSettings): Promise<FormattedText | undefined> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.previewOverviewSettings, { settings }),
    ).then((r) => r.shown);
  }

  /** ABORTED "stale" when somebody else saved since. */
  save(idempotencyKey: string, settings: OverviewSettings): Promise<SaveOverviewSettingsResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.saveOverviewSettings, { idempotencyKey, settings }),
    );
  }
}
