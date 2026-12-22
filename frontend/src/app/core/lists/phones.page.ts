import { DOCUMENT } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { I18n, I18nKey } from '../i18n/i18n';
import { countryName } from '../people/contact';
import { numericDate, value } from '../people/labels';
import { officeView } from '../people/office';
import { SessionStore } from '../rpc/session.store';
import { saveFile } from '../save-file';
import { ListsApi, PhoneList } from './lists.api';
import { PeopleTabs } from './people-tabs';
import { COLUMNS, Column, childRows, found, sorted } from './phone-list';
import { PlaceChoice, PlaceFilter, shownChoice } from './place-filter';

const LABELS: Readonly<Record<Column, I18nKey>> = {
  name: 'lists.col.name',
  birth: 'lists.col.birth',
  class: 'lists.col.class',
  role: 'lists.col.role',
  private: 'lists.col.private',
  work: 'lists.col.work',
  mobile: 'lists.col.mobile',
  email: 'lists.col.email',
  address: 'lists.col.address',
};

/**
 * *Telefonnummern* (board ContactList; REQ-CUST-GOV-049; UJ-17.S120 to S123, E121, E123, E126): every child the reader may see, with her homes and
 * her contact persons. The server sends the whole list once; the filter, the search and the sorting work on it here, so they answer while somebody
 * types. The PDF holds what the page shows, in its order.
 */
@Component({
  selector: 'sk-phones-page',
  imports: [Button, Chip, Icon, PeopleTabs, PlaceFilter, RouterLink],
  templateUrl: './phones.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PhonesPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(ListsApi);
  private readonly session = inject(SessionStore);
  private readonly document = inject(DOCUMENT);
  protected readonly value = value;
  protected readonly columns = COLUMNS;
  /** The columns of the table; the other ones stand below the name. */
  protected readonly heads = [
    'name',
    'role',
    'private',
    'work',
    'mobile',
    'email',
  ] as const satisfies readonly Column[];
  protected readonly labels = LABELS;

  protected readonly list = signal<PhoneList | null>(null);
  protected readonly failed = signal(false);
  protected readonly picked = signal<PlaceChoice>({ siteId: '', levelId: '' });
  protected readonly notKept = signal(false);
  protected readonly text = signal('');
  protected readonly column = signal<Column | ''>('');
  protected readonly order = signal<{ column: Column; down: boolean }>({ column: 'name', down: false });
  protected readonly printing = signal(false);
  protected readonly notPrinted = signal(false);

  protected readonly office = computed(() => officeView(this.session.view()));
  protected readonly today = computed(() => numericDate(this.session.me()?.today));
  protected readonly rows = computed(() =>
    childRows(this.list()?.children ?? [], (code) => countryName(code, this.i18n.locale())),
  );
  protected readonly choice = computed(() => {
    const head = this.list()?.head;
    return shownChoice(this.picked(), head?.sites ?? [], head?.levels ?? [], this.rows());
  });
  private readonly there = computed(() => {
    const { siteId, levelId } = this.choice();
    return this.rows().filter((r) => (!siteId || r.siteId === siteId) && (!levelId || r.levelId === levelId));
  });
  protected readonly shown = computed(() => {
    const { column, down } = this.order();
    return sorted(found(this.there(), { text: this.text(), column: this.column() }), column, down, this.i18n.locale());
  });
  protected readonly searching = computed(() => this.text().trim() !== '');
  protected readonly narrowed = computed(() => this.choice().siteId !== '' || this.choice().levelId !== '');
  protected readonly count = computed(() => {
    const [n, of] = [this.shown().length, this.there().length];
    if (this.searching()) return this.i18n.t('lists.count.found', { n, of });
    return this.i18n.t(of === 1 ? 'lists.count.one' : 'lists.count.other', { n: of });
  });

  constructor() {
    let latest = 0;
    let first = true;
    effect(() => {
      this.api.changes();
      const call = ++latest;
      untracked(() =>
        this.api.phones().then(
          (list) => {
            if (call !== latest) return;
            this.list.set(list);
            this.failed.set(false);
            // What she chose on this page stays when the list loads again.
            if (first)
              this.picked.set({ siteId: list.head.scope?.siteId ?? '', levelId: list.head.scope?.levelId ?? '' });
            first = false;
          },
          (error: unknown) => {
            console.warn('the telephone list did not load', error);
            if (call === latest) this.failed.set(true);
          },
        ),
      );
    });
  }

  protected async pick(choice: PlaceChoice): Promise<void> {
    this.picked.set(choice);
    this.notKept.set(false);
    try {
      await this.api.choose(choice);
    } catch (error) {
      console.warn('the choice of the site and the level was not kept', error);
      if (this.picked() === choice) this.notKept.set(true);
    }
  }

  protected showAll(): void {
    this.text.set('');
    void this.pick({ siteId: '', levelId: '' });
  }

  protected chooseColumn(column: string): void {
    this.column.set(column as Column | '');
  }

  /** The head of a column: a second click turns the order round. */
  protected sortBy(column: Column): void {
    this.order.update((o) => ({ column, down: o.column === column && !o.down }));
  }

  protected chooseOrder(column: string): void {
    this.order.set({ column: column as Column, down: false });
  }

  protected turn(): void {
    this.order.update((o) => ({ ...o, down: !o.down }));
  }

  protected async pdf(): Promise<void> {
    if (this.printing() || this.shown().length === 0) return;
    this.printing.set(true);
    this.notPrinted.set(false);
    try {
      const ids = this.shown().map((r) => r.id);
      saveFile(this.document, await this.api.phonesPdf(this.choice(), ids));
    } catch (error) {
      console.warn('the telephone list was not exported', error);
      this.notPrinted.set(true);
    } finally {
      this.printing.set(false);
    }
  }
}
