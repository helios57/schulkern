import {
  ChangeDetectionStrategy,
  Component,
  DOCUMENT,
  DestroyRef,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { DateDots } from '../../ui/date-input';
import {
  GetLunchListResponse,
  LunchDay,
  LunchGroup,
  LunchGroupKind,
  LunchListView,
  LunchNote,
  LunchPerson,
} from '../../../gen/schulkern/meals/v1/lunch_list';
import { KitchenTag, KitchenTagState, MealMenu } from '../../../gen/schulkern/meals/v1/meals';
import { PeopleSearch } from '../../core/lists/people-search';
import { ListSearch } from '../../core/lists/search';
import { I18n } from '../../core/i18n/i18n';
import { KeptChoice } from '../../core/lists/kept-choice';
import { PlaceChoice, PlaceFilter } from '../../core/lists/place-filter';
import { numericDate, parseDate, value } from '../../core/people/labels';
import { injectLive } from '../../core/rpc/connects';
import { newestOf } from '../../core/rpc/live-api';
import { SessionStore } from '../../core/rpc/session.store';
import { saveFile } from '../../core/save-file';
import { DailyTabs } from '../../core/shell/daily-tabs';
import { Button } from '../../ui/button';
import { Chip, ChipTone } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { menuName, weekdayName, weekdayOf } from './labels';
import { LunchApi } from './lunch.api';
import { allergenName } from './menu-plan';

/**
 * *Anmeldungen Mittagessen* (board LunchList; slice 7B.7, UJ-03.S88, S89): the week as it is registered, or a day as it really is, live, by level, then the
 * staff, the guests and the visits; below them the children who bring their own food. The number of a day is the kitchen's. Only the kitchen and the care
 * staff read the hints.
 */
@Component({
  selector: 'sk-lunch-page',
  imports: [DateDots, Button, Chip, DailyTabs, Field, Icon, Input, PeopleSearch, PlaceFilter],
  templateUrl: './lunch.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class LunchPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LunchApi);
  private readonly session = inject(SessionStore);
  private readonly document = inject(DOCUMENT);
  protected readonly value = value;
  protected readonly search = new ListSearch();

  protected readonly week = signal(true);
  protected readonly dayTyped = signal<string | undefined>(undefined);
  protected readonly kept = new KeptChoice((c) => this.api.choose(c));
  protected readonly answer = signal<GetLunchListResponse | undefined>(undefined);
  /** Whether the answer is the week. */
  private readonly answered = signal(true);
  protected readonly failed = signal(false);
  protected readonly live = injectLive(this.failed);

  private readonly day = computed(() => (this.dayTyped() === undefined ? undefined : parseDate(this.dayTyped()!)));
  protected readonly wrongDay = computed(() => this.dayTyped() !== undefined && !this.day());
  protected readonly dayField = computed(
    () => this.dayTyped() ?? numericDate(this.answer()?.today ?? this.session.me()?.today),
  );
  protected readonly choice = computed<PlaceChoice>(() => {
    const a = this.answer();
    return this.opened() ? this.kept.picked() : { siteId: a?.siteId ?? '', levelId: a?.levelId ?? '' };
  });
  private readonly opened = signal(false);

  protected readonly title = computed(() => {
    const a = this.answer();
    const site = a && a.sites.length > 1 ? a.sites.find((s) => s.id === a.siteId)?.name : '';
    return [this.i18n.t('meals.lunch.title'), site].filter(Boolean).join(' ');
  });
  protected readonly days = computed(() => {
    const a = this.answer();
    // Until the other view has answered, the days of the one before do not stand under its name.
    if (this.answered() !== this.week()) return [];
    return (a?.days ?? [])
      .map((full) => ({ full, d: this.found(full) }))
      .map(({ full, d }) => ({
        id: numericDate(d.day),
        name: `${weekdayName(this.i18n, weekdayOf(d.day!))}, ${numericDate(d.day)}`,
        total: a!.noNumbers ? '' : this.search.on() ? this.some(d, full.portions) : this.portions(d.portions),
        none: this.none(full),
        groups: d.groups.map((g, n) => ({
          id: `${g.kind} ${g.levelId} ${n}`,
          head: this.head(g),
          people: this.rows(g.people),
        })),
        own: {
          head: this.counted(this.i18n.t('meals.lunch.own'), d.ownFood.length),
          people: this.rows(d.ownFood),
          names: d.ownFood.map((p) => p.name).join(', '),
        },
      }));
  });

  /** The day with whom the search leaves, by the name that is shown and the level. */
  private found(d: LunchDay): LunchDay {
    if (!this.search.on()) return d;
    const groups = d.groups.map((g) => ({ ...g, people: [...this.search.find(g.people, (p) => [p.name, g.name])] }));
    return {
      ...d,
      groups: groups.filter((g) => g.people.length > 0),
      ownFood: [...this.search.find(d.ownFood, (p) => [p.name])],
    };
  }
  /** "2 von 31 Portionen": how many of a day the search found. */
  private some(d: LunchDay, of: number): string {
    return this.i18n.t('meals.lunch.portions.found', { n: d.groups.reduce((n, g) => n + g.people.length, 0), of });
  }
  private readonly rowsOf = (d: LunchDay) => [...d.groups.flatMap((g) => g.people), ...d.ownFood];
  private readonly here = computed(() =>
    this.answered() === this.week() ? (this.answer()?.days ?? []).flatMap((d) => this.rowsOf(this.found(d))) : [],
  );
  protected readonly shown = computed(() => new Set(this.here().map((p) => p.id)).size);
  protected readonly of = computed(() => {
    const a = this.answer();
    // Whoever reads no numbers gets none by a search either.
    return a?.noNumbers ? undefined : new Set((a?.days ?? []).flatMap((d) => this.rowsOf(d)).map((p) => p.id)).size;
  });

  private readonly picks = signal(0);
  private readonly loads = newestOf();

  constructor() {
    effect(() => {
      this.api.changes();
      this.week();
      this.day();
      this.picks();
      untracked(() => void this.load());
    });
    inject(DestroyRef).onDestroy(() => this.loads());
  }

  private async load(): Promise<void> {
    if (!this.week() && this.wrongDay()) return;
    const newest = this.loads();
    const opened = this.opened();
    const week = this.week();
    try {
      const a = await this.api.list({
        view: week ? LunchListView.LUNCH_LIST_VIEW_WEEK : LunchListView.LUNCH_LIST_VIEW_DAY,
        day: week ? undefined : this.day(),
        ...this.kept.picked(),
        kept: !opened,
      });
      if (!newest()) return;
      if (!opened) {
        this.kept.open({ siteId: a.siteId, levelId: a.levelId });
        this.opened.set(true);
      }
      this.answer.set(a);
      this.answered.set(week);
      this.failed.set(false);
    } catch (error) {
      console.warn('the lunch list did not load', error);
      if (newest()) this.failed.set(true);
    }
  }

  protected retry(): void {
    void this.load();
  }

  private portions(n: number): string {
    const text = this.i18n.t(n === 1 ? 'meals.lunch.portions.one' : 'meals.lunch.portions.many', { n });
    // Beside the children of one level the number is everybody's.
    const a = this.answer();
    if (!a?.levelId) return text;
    return `${text} (${this.i18n.t(a.siteId ? 'meals.lunch.ofSite' : 'meals.lunch.ofAll')})`;
  }

  private counted(name: string, n: number): string {
    return this.answer()?.noNumbers ? name : `${name} (${n})`;
  }

  /** A weekday without lunch says so in the week; a day on which nobody is registered in its own words. */
  private none(d: LunchDay): string {
    if (this.answer()?.noNumbers && d.served) return '';
    if (d.groups.length > 0 || (d.portions > 0 && this.answer()?.levelId)) return '';
    return this.i18n.t(this.week() && !d.served ? 'meals.lunch.closed' : 'meals.lunch.none');
  }

  private head(g: LunchGroup): string {
    const t = this.i18n;
    switch (g.kind) {
      case LunchGroupKind.LUNCH_GROUP_KIND_STAFF:
        return this.counted(t.t('meals.lunch.staff'), g.people.length);
      case LunchGroupKind.LUNCH_GROUP_KIND_GUESTS:
        return this.counted(t.t('meals.lunch.guests'), g.people.length);
      case LunchGroupKind.LUNCH_GROUP_KIND_VISITS:
        return this.counted(t.t('meals.lunch.visits'), g.people.length);
      default:
        return this.counted(g.levelId ? g.name : t.t('meals.lunch.noLevel'), g.people.length);
    }
  }

  private rows(people: readonly LunchPerson[]) {
    return people.map((p) => ({
      name: p.name,
      note: this.note(p),
      menu: p.menu > MealMenu.MEAL_MENU_STANDARD ? menuName(this.i18n, p.menu) : '',
      noMidday: p.noMidday,
      tags: p.tags.map((t) => this.tag(t)),
    }));
  }

  /** A tag in the words of the kitchen list. */
  private tag(t: KitchenTag): { text: string; tone: ChipTone } {
    const allergen = allergenName(this.i18n, t.allergen);
    switch (t.state) {
      case KitchenTagState.KITCHEN_TAG_STATE_ANAPHYLAXIS:
        return { text: this.i18n.t('meals.kitchen.alarm', { allergen }), tone: 'danger' };
      case KitchenTagState.KITCHEN_TAG_STATE_IN_MENU:
        return { text: this.i18n.t('meals.kitchen.inMenu', { allergen }), tone: 'warn' };
      case KitchenTagState.KITCHEN_TAG_STATE_ASK_PARENTS:
        return { text: this.i18n.t('meals.kitchen.askParents'), tone: 'danger' };
      default:
        return { text: allergen, tone: 'neutral' };
    }
  }

  /** "ab 10:00", "bis 14:30", "nicht da 09:00–10:00", "unterwegs". */
  private note(p: LunchPerson): string {
    const { from, until } = p;
    const t = this.i18n;
    switch (p.note) {
      case LunchNote.LUNCH_NOTE_AWAY:
        return t.t('meals.lunch.away');
      case LunchNote.LUNCH_NOTE_GONE:
        return t.t('meals.lunch.gone', { from, until });
      case LunchNote.LUNCH_NOTE_PARTLY:
        return [from && t.t('meals.lunch.from', { from }), until && t.t('meals.lunch.until', { until })]
          .filter(Boolean)
          .join(', ');
      default:
        return '';
    }
  }

  protected pick(choice: PlaceChoice): void {
    void this.kept.pick(choice);
    this.picks.update((n) => n + 1);
  }

  protected readonly printing = signal(false);
  protected readonly printFailed = signal(false);

  protected async print(): Promise<void> {
    const a = this.answer();
    const day = this.week() ? a?.day : (this.day() ?? a?.day);
    if (!day || this.printing()) return;
    this.printing.set(true);
    this.printFailed.set(false);
    try {
      const ids = this.here().map((p) => p.id);
      saveFile(
        this.document,
        await this.api.week(day, this.choice(), this.week() ? this.search.printed(ids) : undefined),
      );
    } catch (error) {
      console.warn('the week was not made', error);
      this.printFailed.set(true);
    } finally {
      this.printing.set(false);
    }
  }
}
