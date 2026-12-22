import { DOCUMENT } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  computed,
  effect,
  inject,
  linkedSignal,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { RouterLink } from '@angular/router';
import { ListKind } from '../../../gen/schulkern/core/v1/lists';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { I18n, I18nKey } from '../i18n/i18n';
import { WayBack } from '../way-back';
import { countryName } from '../people/contact';
import { numericDate, value } from '../people/labels';
import { officeView } from '../people/office';
import { SessionStore } from '../rpc/session.store';
import { saveFile } from '../save-file';
import { ListsApi, PhoneList } from './lists.api';
import { KeptChoice, oneAtATime } from './kept-choice';
import { PeopleTabs } from './people-tabs';
import { COLUMNS, Column, childRows, found, sorted } from './phone-list';
import { PlaceFilter, placeLine, shownChoice } from './place-filter';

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

/** How many children the page draws at once, and in each frame after it. */
const FIRST_CHILDREN = 40;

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
  private readonly search = viewChild<ElementRef<HTMLInputElement>>('search');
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
  protected readonly kept = new KeptChoice((c) => this.api.choose(ListKind.LIST_KIND_PHONES, c));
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
    return shownChoice(this.kept.picked(), head?.sites ?? [], head?.levels ?? [], this.rows());
  });
  private readonly there = computed(() => {
    const { siteId, levelId } = this.choice();
    return this.rows().filter((r) => (!siteId || r.siteId === siteId) && (!levelId || r.levelId === levelId));
  });
  protected readonly shown = computed(() => {
    const { column, down } = this.order();
    return sorted(found(this.there(), { text: this.text(), column: this.column() }), column, down, this.i18n.locale());
  });
  /** The site and the level in words, for a printout of the page. */
  protected readonly printed = computed(() =>
    [placeLine(this.i18n, this.choice(), this.list()?.head), this.count()].filter(Boolean).join(' · '),
  );
  /** What somebody asked for; a list that only loaded again is no other question. */
  private readonly question = computed(() => {
    const { siteId, levelId } = this.choice();
    const { column, down } = this.order();
    return JSON.stringify([siteId, levelId, this.text(), this.column(), column, down]);
  });
  /** How many children are drawn: the first screens at once, the others in the frames that follow, so 300 children answer while somebody types. */
  private readonly limit = linkedSignal({ source: this.question, computation: () => FIRST_CHILDREN });
  protected readonly drawn = computed(() => this.shown().slice(0, this.limit()));
  protected readonly searching = computed(() => this.text().trim() !== '');
  protected readonly narrowed = computed(() => this.choice().siteId !== '' || this.choice().levelId !== '');
  protected readonly count = computed(() => {
    const [n, of] = [this.shown().length, this.there().length];
    if (this.searching()) return this.i18n.t(n === 1 ? 'lists.count.foundOne' : 'lists.count.found', { n, of });
    return this.i18n.t(of === 1 ? 'lists.count.one' : 'lists.count.other', { n: of });
  });

  constructor() {
    const wayBack = inject(WayBack);
    wayBack.keep('phones.text', this.text);
    wayBack.keep('phones.column', this.column);
    wayBack.keep('phones.order', this.order);
    const load = oneAtATime(async () => {
      try {
        const list = await this.api.phones();
        this.list.set(list);
        this.failed.set(false);
        this.kept.open(list.head.scope);
      } catch (error) {
        console.warn('the telephone list did not load', error);
        this.failed.set(true);
      }
    });
    effect(() => {
      this.api.changes();
      untracked(() => void load());
    });
    effect((onCleanup) => {
      const n = this.limit();
      if (n >= this.shown().length) return;
      const frame = requestAnimationFrame(() => this.limit.set(n + FIRST_CHILDREN));
      onCleanup(() => cancelAnimationFrame(frame));
    });
  }

  /** Empties the search. The button goes with the empty list, so the focus moves to the field. */
  protected clearSearch(): void {
    this.text.set('');
    this.search()?.nativeElement.focus();
  }

  protected showAll(): void {
    this.clearSearch();
    void this.kept.pick({ siteId: '', levelId: '' });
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
