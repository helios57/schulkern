import { DOCUMENT } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  computed,
  effect,
  inject,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { ListKind } from '../../../gen/schulkern/core/v1/lists';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';
import { I18n, I18nKey } from '../i18n/i18n';
import { checked, numericDate, value } from '../people/labels';
import { SessionStore } from '../rpc/session.store';
import { saveFile } from '../save-file';
import { School } from '../school';
import { SEARCHED, SORTED, Searched, Sorted, foundChildren, levelGroups } from './class-list';
import { ClassList, ListsApi } from './lists.api';
import { KeptChoice, oneAtATime } from './kept-choice';
import { PeopleTabs } from './people-tabs';
import { PlaceFilter, placeLine, shownChoice } from './place-filter';

const LABELS: Readonly<Record<Searched, I18nKey>> = {
  class: 'lists.col.class',
  lastName: 'lists.col.lastName',
  firstName: 'lists.col.firstName',
  level: 'lists.filter.level',
  coach: 'lists.col.coach',
};

/**
 * *Klassenliste* (board ClassList; REQ-CUST-GOV-052; UJ-17.S125 to S127, E127): the children of a school year by level and class with their coach. The
 * filter by site and level is the one of the telephone list and is kept with it; the school year is not kept. Every number counts what is shown.
 */
@Component({
  selector: 'sk-class-list-page',
  imports: [Button, Icon, PeopleTabs, PlaceFilter],
  templateUrl: './class-list.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ClassListPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(ListsApi);
  private readonly school = inject(School);
  private readonly session = inject(SessionStore);
  private readonly document = inject(DOCUMENT);
  protected readonly value = value;
  private readonly search = viewChild<ElementRef<HTMLInputElement>>('search');
  protected readonly checked = checked;
  protected readonly searched = SEARCHED;
  protected readonly sortable = SORTED;
  protected readonly labels = LABELS;

  protected readonly list = signal<ClassList | null>(null);
  protected readonly failed = signal(false);
  /** The year to show; '' for the running one. */
  protected readonly yearId = signal('');
  protected readonly kept = new KeptChoice((c) => this.api.choose(ListKind.LIST_KIND_CLASSES, c));
  protected readonly text = signal('');
  protected readonly column = signal<Searched | ''>('');
  protected readonly sort = signal<Sorted>('lastName');
  /** *Coach mitdrucken*: off, so a printout leaves the coach out. */
  protected readonly withCoach = signal(false);
  protected readonly printing = signal(false);
  protected readonly notPrinted = signal(false);

  protected readonly year = computed(() => {
    const l = this.list();
    return l?.years.find((y) => y.id === l.yearId)?.name ?? '';
  });
  protected readonly title = computed(() =>
    this.i18n.t('lists.classes.title', { school: this.school.name(), year: this.year() }),
  );
  protected readonly choice = computed(() => {
    const l = this.list();
    return shownChoice(this.kept.picked(), l?.head.sites ?? [], l?.head.levels ?? [], l?.children ?? []);
  });
  private readonly there = computed(() => {
    const { siteId, levelId } = this.choice();
    const all = this.list()?.children ?? [];
    return all.filter((c) => (!siteId || c.siteId === siteId) && (!levelId || c.levelId === levelId));
  });
  private readonly found = computed(() =>
    foundChildren(this.there(), this.text(), this.column(), this.list()?.head.levels ?? []),
  );
  protected readonly groups = computed(() => {
    const head = this.list()?.head;
    const sites = this.choice().siteId || (head?.sites.length ?? 0) < 2 ? [] : head!.sites;
    return levelGroups(this.found(), head?.levels ?? [], sites, this.sort(), this.i18n.locale());
  });
  /** A school with one level or one class sees no heading for it. */
  protected readonly byLevel = computed(() => (this.list()?.head.levels.length ?? 0) > 1);
  protected readonly byClass = computed(() => new Set(this.list()?.children.map((c) => c.className)).size > 1);
  /** Today, the site and the level in words, for a printout of the page. */
  protected readonly printed = computed(() =>
    [
      this.i18n.t('lists.asOf', { date: numericDate(this.session.me()?.today) }),
      placeLine(this.i18n, this.choice(), this.list()?.head),
      this.count(),
    ]
      .filter(Boolean)
      .join(' · '),
  );
  protected readonly searching = computed(() => this.text().trim() !== '');
  protected readonly narrowed = computed(() => this.choice().siteId !== '' || this.choice().levelId !== '');
  protected readonly shown = computed(() => this.found().length);
  protected readonly count = computed(() =>
    this.searching()
      ? this.i18n.t(this.shown() === 1 ? 'lists.count.foundOne' : 'lists.count.found', {
          n: this.shown(),
          of: this.there().length,
        })
      : this.children(this.shown()),
  );

  constructor() {
    const load = oneAtATime(async () => {
      const year = this.yearId();
      try {
        const list = await this.api.classes(year);
        // Another year was chosen meanwhile: its list comes next.
        if (year !== this.yearId()) return;
        this.list.set(list);
        this.failed.set(false);
        this.kept.open(list.head.scope);
      } catch (error) {
        console.warn('the class list did not load', error);
        this.failed.set(true);
      }
    });
    effect(() => {
      this.api.changes();
      this.yearId();
      untracked(() => void load());
    });
  }

  protected children(n: number): string {
    return this.i18n.t(n === 1 ? 'lists.count.one' : 'lists.count.other', { n });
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
    this.column.set(column as Searched | '');
  }

  protected chooseSort(column: string): void {
    this.sort.set(column as Sorted);
  }

  protected async pdf(): Promise<void> {
    const l = this.list();
    if (!l || this.printing() || this.shown() === 0) return;
    this.printing.set(true);
    this.notPrinted.set(false);
    try {
      const ids = this.groups().flatMap((g) => g.classes.flatMap((c) => c.children.map((x) => x.studentId)));
      saveFile(this.document, await this.api.classesPdf(l.yearId, this.choice(), ids, this.withCoach()));
    } catch (error) {
      console.warn('the class list was not exported', error);
      this.notPrinted.set(true);
    } finally {
      this.printing.set(false);
    }
  }
}
