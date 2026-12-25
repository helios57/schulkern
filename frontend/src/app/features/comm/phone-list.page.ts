import { DOCUMENT } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { GrpcError, GrpcStatus } from 'nggorpc';
import {
  GetPhoneEntriesResponse,
  GetPhoneListResponse,
  PhoneListGroup,
} from '../../../gen/schulkern/comm/v1/phone_list';
import { PeopleSearch } from '../../core/lists/people-search';
import { ListSearch } from '../../core/lists/search';
import { I18n } from '../../core/i18n/i18n';
import { value } from '../../core/people/labels';
import { saveFile } from '../../core/save-file';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';
import { PhoneApi } from './phone.api';
import { PhoneEntries } from './phone-entries';
import { PhoneRows } from './phone-rows';
import { PostTabs } from './post-tabs';

/**
 * *Telefonnummern zum Abmachen* for the parents (board PhoneList; REQ-CUST-COMM-017; UJ-04.S12, E11, E53): the lists of her children, live, and below
 * them the numbers she releases for each child she decides for.
 */
@Component({
  selector: 'sk-phone-list-page',
  imports: [Button, Icon, PeopleSearch, PhoneEntries, PhoneRows, PostTabs],
  templateUrl: './phone-list.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PhoneListPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(PhoneApi);
  private readonly document = inject(DOCUMENT);
  protected readonly value = value;
  protected readonly search = new ListSearch();
  protected readonly data = signal<GetPhoneListResponse | undefined>(undefined);
  protected readonly entries = signal<GetPhoneEntriesResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  /** There is no list for her: none of her children is at the school. */
  protected readonly nobody = signal(false);
  protected readonly listId = signal('');
  protected readonly printing = signal(false);
  protected readonly notPrinted = signal(false);

  protected readonly group = computed(() => {
    const d = this.data();
    return d?.groups.find((g) => g.id === d.listId);
  });
  /** *Telefonnummern zum Abmachen – Standort Spielhausen, Mittelstufe*. */
  protected readonly title = computed(() => {
    const g = this.group();
    return g ? `${this.i18n.t('comm.phones.title')} – ${this.where(g)}` : this.i18n.t('comm.phones.title');
  });
  protected readonly pupils = computed(() =>
    this.search.find(this.data()?.pupils ?? [], (p) => [p.firstName, p.lastName]),
  );
  protected readonly count = computed(() => {
    const n = this.pupils().length;
    return this.i18n.t(n === 1 ? 'comm.phones.count.one' : 'comm.phones.count.many', { n });
  });

  constructor() {
    let latest = 0;
    effect(() => {
      this.api.changes();
      const listId = this.listId();
      const call = ++latest;
      untracked(() => void this.load(listId, () => call === latest));
    });
  }

  private async load(listId: string, current: () => boolean): Promise<void> {
    try {
      const [data, entries] = await Promise.all([this.api.list(listId), this.api.entries('')]);
      if (!current()) return;
      this.data.set(data);
      this.entries.set(entries);
      this.nobody.set(false);
      this.failed.set(false);
    } catch (error) {
      if (!current()) return;
      const refused = error instanceof GrpcError && error.code === GrpcStatus.PERMISSION_DENIED;
      // The chosen list is not hers any more: the child has another level. Her first one opens instead.
      if (refused && listId) return this.listId.set('');
      this.data.set(undefined);
      this.entries.set(undefined);
      this.nobody.set(refused);
      this.failed.set(!refused);
    }
  }

  protected where(g: PhoneListGroup): string {
    const name = g.name || this.i18n.t('comm.phones.noLevel');
    return g.site ? this.i18n.t('comm.phones.at', { site: g.site, name }) : name;
  }

  protected async pdf(): Promise<void> {
    const listId = this.data()?.listId;
    if (!listId || this.printing()) return;
    this.printing.set(true);
    this.notPrinted.set(false);
    try {
      const { fileName, data } = await this.api.pdf({
        listId,
        siteId: '',
        levelId: '',
        search: this.search.printed(this.pupils().map((p) => p.studentId)),
      });
      saveFile(this.document, { fileName, data, contentType: 'application/pdf' });
    } catch (error) {
      console.warn('the phone list was not exported', error);
      this.notPrinted.set(true);
    } finally {
      this.printing.set(false);
    }
  }
}
