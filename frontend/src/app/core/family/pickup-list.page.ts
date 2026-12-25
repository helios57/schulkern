import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import type { GetPickupListResponse } from '../../../gen/schulkern/core/v1/pickup';
import { Role } from '../../../gen/schulkern/core/v1/session';
import type { Phone } from '../../../gen/schulkern/core/v1/people';
import { PeopleSearch } from '../lists/people-search';
import { ListSearch } from '../lists/search';
import { I18n } from '../i18n/i18n';
import { formatPhone, phoneKey } from '../people/contact';
import { numericDate, value } from '../people/labels';
import { ReportSlot } from '../people/report-slot';
import { injectLive } from '../rpc/connects';
import { SessionStore } from '../rpc/session.store';
import { PickupApi } from './pickup.api';
import { RestrictionBanner } from './restriction-banner';

/**
 * *Abholen* (board Guardians, state *Betreuung: Abholverbot*; slice 9B.2, UJ-10.S2, S3): every child with who may collect her today, and in
 * red who may not. The care staff start here; the office reaches it from the pickup restrictions. It follows live.
 */
@Component({
  selector: 'sk-pickup-list-page',
  imports: [PeopleSearch, ReportSlot, RestrictionBanner],
  templateUrl: './pickup-list.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PickupListPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(PickupApi);
  protected readonly value = value;
  protected readonly day = numericDate;
  protected readonly search = new ListSearch();
  protected readonly data = signal<GetPickupListResponse | null>(null);
  protected readonly failed = signal(false);
  protected readonly live = injectLive(this.failed);
  private readonly session = inject(SessionStore);
  /** The care staff start here, so the line with their open fields of the year reports stands here (UJ-02.S88). */
  protected readonly starts = computed(() => this.session.view() === Role.ROLE_CARE_STAFF);

  constructor() {
    let latest = 0;
    effect(() => {
      this.api.changes();
      const query = this.search.text().trim();
      const call = ++latest;
      untracked(() =>
        this.api.list(query).then(
          (data) => {
            if (call !== latest) return;
            this.data.set(data);
            this.failed.set(false);
          },
          (error: unknown) => {
            console.warn('the pickup list did not load', error);
            if (call === latest) this.failed.set(true);
          },
        ),
      );
    });
  }

  protected phoneText(p: Phone): string {
    return `${this.i18n.t(phoneKey(p.kind))} ${formatPhone(p.number)}`;
  }
}
