import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { OverrideRequest, OverrideStatus } from '../../../gen/schulkern/core/v1/override';
import { RouterLink } from '@angular/router';
import { PeopleSearch } from '../lists/people-search';
import { ListSearch } from '../lists/search';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { I18n } from '../i18n/i18n';
import { SessionStore } from '../rpc/session.store';
import { grouped, kindText, ownerText, sameDays, siblings, warningText, whatText } from './request';
import { RequestCard } from './request-card';
import { RequestsApi } from './requests.api';

/**
 * The school admin's requests (board Requests, RequestsPhone; slice 2D.4; UJ-17.S45, S46, E21): every open request of
 * the school with who asks, for whom, what, the warnings and the owner of the rule, and *Entschieden* with the result.
 * A request opens in the detail, where the school admin decides it; on a phone the detail takes the place of the list.
 * The open reports of one child's absences stand side by side, and after the decision of one the page names the others. Live.
 */
@Component({
  selector: 'sk-requests-page',
  imports: [Chip, Icon, PeopleSearch, RequestCard, RouterLink],
  templateUrl: './requests.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class RequestsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(RequestsApi);
  private readonly session = inject(SessionStore);
  /** The requests for other half-days stand beside these while the feature schedules is on (milestone 5B; UJ-02.S4). */
  protected readonly halfDays = computed(() => this.session.features().includes('schedules'));

  protected readonly decided = signal(false);
  protected readonly items = signal<OverrideRequest[]>([]);
  protected readonly search = new ListSearch();
  protected readonly listed = computed(() =>
    this.search.find(this.items(), (r) => [r.studentName, r.className, whatText(this.i18n, r)]),
  );
  /** The open reports of the same child that are left after the decision of one. */
  protected readonly left = signal<OverrideRequest[]>([]);
  protected readonly loaded = signal(false);
  protected readonly failed = signal(false);
  protected readonly selectedId = signal('');
  protected readonly approvedStatus = OverrideStatus.OVERRIDE_STATUS_APPROVED;

  /** The selected request while it is still in the list. */
  protected readonly current = computed(() => this.items().find((r) => r.id === this.selectedId()));
  protected readonly selected = computed(() => this.current() !== undefined);
  /** The selected request as a list of one, so its card is made anew for every request. */
  protected readonly shown = computed(() => this.items().filter((r) => r.id === this.selectedId()));
  protected readonly count = computed(
    () => this.i18n.t(this.decided() ? 'requests.tab.decided' : 'requests.tab.open') + ` · ${this.items().length}`,
  );

  constructor() {
    let latest = 0;
    effect(() => {
      this.api.changes();
      const decided = this.decided();
      const call = ++latest;
      untracked(() =>
        this.api.list({ decided }).then(
          (list) => {
            if (call !== latest) return;
            // The live event of a decision can be here before the answer to it: then the card is gone before it could say so.
            const gone = decided ? undefined : this.current();
            this.items.set(grouped(list));
            if (gone && !list.some((r) => r.id === gone.id)) this.done(gone);
            this.left.update((left) => left.filter((l) => list.some((r) => r.id === l.id)));
            this.loaded.set(true);
            this.failed.set(false);
          },
          (error: unknown) => {
            console.warn('the requests did not load', error);
            if (call === latest) this.failed.set(true);
          },
        ),
      );
    });
  }

  protected what(r: OverrideRequest): string {
    return whatText(this.i18n, r);
  }
  protected kind(r: OverrideRequest): string {
    return kindText(this.i18n, r);
  }
  protected owner(r: OverrideRequest): string {
    return ownerText(this.i18n, r.ownerRole, r.ownerNames);
  }
  protected warnings(r: OverrideRequest): string[] {
    return r.warnings.map((w) => warningText(this.i18n, w));
  }

  protected same(r: OverrideRequest): OverrideRequest[] {
    return sameDays(this.items(), r);
  }

  protected show(decided: boolean): void {
    this.selectedId.set('');
    this.left.set([]);
    this.decided.set(decided);
  }

  protected open(id: string): void {
    this.left.set([]);
    this.selectedId.set(id);
  }

  protected close(): void {
    this.selectedId.set('');
  }

  /** The request was decided: the list reloads with the event, the detail leaves with the request; what else waits for the child is named. */
  protected done(r: OverrideRequest): void {
    this.selectedId.set('');
    this.left.set(siblings(this.items(), r));
  }
}
