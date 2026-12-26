import { DOCUMENT, NgComponentOutlet } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { ListKind } from '../../../gen/schulkern/core/v1/lists';
import { PeopleSearch } from './people-search';
import { ListSearch } from './search';
import { YearPart } from '../../../gen/schulkern/core/v1/year_parts';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { I18n, I18nKey } from '../i18n/i18n';
import { Leave, LeaveQuestion } from '../leave';
import { checked, numericDate, value } from '../people/labels';
import { SessionStore } from '../rpc/session.store';
import { saveFile } from '../save-file';
import { School } from '../school';
import { SEARCHED, SORTED, Searched, Sorted, foundChildren, levelGroups } from './class-list';
import { ClassList, ListsApi } from './lists.api';
import { KeptChoice, oneAtATime } from './kept-choice';
import { nextYear, askedYear, yearIsGone } from './next-year';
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
  imports: [Button, Chip, Icon, LeaveQuestion, NgComponentOutlet, PeopleSearch, PeopleTabs, PlaceFilter],
  providers: [Leave],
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
  private readonly leave = inject(Leave);
  protected readonly value = value;
  protected readonly search = new ListSearch();
  protected readonly field = viewChild(PeopleSearch);
  protected readonly checked = checked;
  protected readonly searched = computed(() => SEARCHED.filter((c) => c !== 'coach' || !this.hidden()));
  protected readonly sortable = computed(() => SORTED.filter((c) => c !== 'coach' || !this.hidden()));
  protected readonly labels = LABELS;

  protected readonly list = signal<ClassList | null>(null);
  protected readonly failed = signal(false);
  /** The year to show; '' for the running one. */
  protected readonly yearId = signal(askedYear());
  protected readonly kept = new KeptChoice((c) => this.api.choose(ListKind.LIST_KIND_CLASSES, c));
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
  /** She has the classes of the year in preparation and not the coaches. */
  protected readonly hidden = computed(() => this.list()?.coachesHidden ?? false);
  protected readonly next = nextYear(YearPart.YEAR_PART_CLASSES, this.list, this.year, () =>
    (this.list()?.children ?? []).map((c) => {
      const about = `${c.firstName} ${c.lastName}`;
      return { id: c.studentId, about, line: `${about}, ${c.className || this.i18n.t('lists.classes.noClass')}` };
    }),
  );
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
    foundChildren(this.there(), this.search.text(), this.column(), this.list()?.head.levels ?? []),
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
      this.next.on() ? this.i18n.t('lists.prepared') : '',
      this.i18n.t('lists.asOf', { date: numericDate(this.session.me()?.today) }),
      placeLine(this.i18n, this.choice(), this.list()?.head),
      this.count(),
    ]
      .filter(Boolean)
      .join(' · '),
  );
  protected readonly narrowed = computed(() => this.choice().siteId !== '' || this.choice().levelId !== '');
  protected readonly shown = computed(() => this.found().length);
  protected readonly count = computed(() =>
    this.search.on()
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
        if (year === this.yearId() && yearIsGone(error, this.yearId)) return;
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

  mayLeave(): Promise<boolean> | boolean {
    return this.leave.mayLeave();
  }

  /** A feedback she types on the year in preparation asks first. */
  protected async chooseYear(event: Event): Promise<void> {
    const select = event.target as HTMLSelectElement;
    const id = select.value;
    if (!(await this.leave.mayLeave())) {
      select.value = this.list()?.yearId ?? '';
      return;
    }
    // The coach is no column of the year in preparation for whoever has the classes alone.
    if (this.column() === 'coach') this.column.set('');
    if (this.sort() === 'coach') this.sort.set('lastName');
    this.yearId.set(id);
  }

  protected children(n: number): string {
    return this.i18n.t(n === 1 ? 'lists.count.one' : 'lists.count.other', { n });
  }

  protected showAll(): void {
    this.field()?.clear();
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
      saveFile(
        this.document,
        await this.api.classesPdf(
          l.yearId,
          this.choice(),
          ids,
          this.withCoach() && !this.hidden(),
          this.search.printed([]),
        ),
      );
    } catch (error) {
      console.warn('the class list was not exported', error);
      this.notPrinted.set(true);
    } finally {
      this.printing.set(false);
    }
  }
}
