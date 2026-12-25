import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { ListStaffPlansResponse, StaffPerson, StaffWeek } from '../../../gen/schulkern/core/v1/staff_plan';
import { PeopleSearch } from '../lists/people-search';
import { ListSearch } from '../lists/search';
import { Button } from '../../ui/button';
import { DateDots } from '../../ui/date-input';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { WEEKDAYS, weekdayName } from '../format/weekdays';
import { I18n } from '../i18n/i18n';
import { PeopleTabs } from '../lists/people-tabs';
import { PlaceChoice, PlaceFilter, shownChoice } from '../lists/place-filter';
import { numericDate, parseDate, value } from '../people/labels';
import { ROLE_KEYS } from '../shell/shell';
import { SessionStore } from '../rpc/session.store';
import { StaffApi } from './staff.api';
import { absenceText, addDays, before, belongs, cellText, count, mondayOf, onDay, partsOf, placeText } from './week';

/**
 * *Einsatzplan* (board StaffPlan; UJ-09.S80, S94): the week of a site, one row per adult with the parts of each weekday, how many are there per
 * part, who has no plan yet and whose time has ended. It follows every change (live).
 */
@Component({
  selector: 'sk-staff-plan-page',
  imports: [Button, DateDots, Field, Icon, Input, PeopleSearch, PeopleTabs, PlaceFilter, RouterLink],
  templateUrl: './staff-plan.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class StaffPlanPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(StaffApi);
  private readonly session = inject(SessionStore);
  protected readonly value = value;
  protected readonly numericDate = numericDate;
  protected readonly search = new ListSearch();
  protected readonly days = WEEKDAYS;

  /** The week that was chosen; the page shows it when its answer is there. */
  private readonly asked = signal<LocalDate | undefined>(undefined);
  /** The date field as typed; it takes any day and shows its week. */
  protected readonly typed = signal('');
  /** An answer with the Monday it is about: no table ever holds the people of one week and the days of another. */
  private readonly shown = signal<{ monday: LocalDate; answer: ListStaffPlansResponse } | null>(null);
  protected readonly answer = computed(() => this.shown()?.answer ?? null);
  protected readonly monday = computed(() => this.shown()?.monday ?? this.asked());
  protected readonly failed = signal(false);
  protected readonly places = computed(() => this.answer()?.places ?? { sites: [], levels: [], hasMidday: false });
  protected readonly parts = computed(() => partsOf(this.places()));
  /** The levels that somebody of the plan has at a site. */
  protected readonly pairs = computed(() =>
    (this.answer()?.weeks ?? []).flatMap((w) => [...w.presences, ...w.plans.flatMap((p) => p.slots)]),
  );
  /** What was chosen, as far as this week has it: the filter, the rows and the numbers all go by it. */
  protected readonly choice = computed(() =>
    shownChoice(this.api.choice(), this.places().sites, this.places().levels, this.pairs()),
  );
  /** The adults of the site and the level, and what the search leaves of them; the totals count these. */
  private readonly placed = computed(() =>
    (this.answer()?.weeks ?? []).filter((w) => belongs(w, this.choice().siteId, this.choice().levelId)),
  );
  private readonly weeks = computed(() => this.search.find(this.placed(), (w) => this.found(w.person!)));
  protected readonly without = computed(() => this.search.find(this.answer()?.withoutPlan ?? [], (p) => this.found(p)));
  protected readonly ended = computed(() => this.search.find(this.answer()?.ended ?? [], (p) => this.found(p)));
  protected readonly shownAdults = computed(() => this.weeks().length + this.without().length + this.ended().length);
  protected readonly allAdults = computed(() => {
    const a = this.answer();
    return this.placed().length + (a?.withoutPlan.length ?? 0) + (a?.ended.length ?? 0);
  });
  protected readonly rows = computed(() => {
    const [monday, places, { siteId }] = [this.shown()?.monday, this.places(), this.choice()];
    if (!monday) return [];
    return this.weeks().map((w) => ({
      id: w.person!.id,
      name: this.name(w.person!),
      meta: this.meta(w, monday),
      cells: this.days.map(
        (d) => cellText(this.i18n, places, onDay(w, monday, d - 1), siteId) || this.i18n.t('staff.free'),
      ),
    }));
  });
  /** "V 3 · M 3 · N 1" per weekday. */
  protected readonly totals = computed(() => {
    const [monday, { siteId, levelId }] = [this.shown()?.monday, this.choice()];
    if (!monday) return [];
    return this.days.map((d) =>
      this.parts()
        .map(
          (p) =>
            `${this.i18n.t(`staff.short.${p as 1 | 2 | 3}`)} ${count(this.weeks(), monday, d - 1, p, siteId, levelId)}`,
        )
        .join(' · '),
    );
  });
  protected readonly wrongDate = computed(() => !parseDate(this.typed()));

  constructor() {
    effect(() => {
      const today = this.session.me()?.today;
      if (today && !untracked(this.asked)) this.show(mondayOf(today));
    });
    effect(() => {
      this.api.changes();
      const monday = this.asked();
      if (monday) void untracked(() => this.load(monday));
    });
  }

  private latest = 0;
  private async load(monday: LocalDate): Promise<void> {
    const call = ++this.latest;
    try {
      const answer = await this.api.plans(monday);
      if (call !== this.latest) return;
      this.shown.set({ monday, answer });
      this.failed.set(false);
    } catch (error) {
      console.warn('the staff plan did not load', error);
      if (call === this.latest) this.failed.set(true);
    }
  }

  protected pick(choice: PlaceChoice): void {
    this.api.choice.set(choice);
  }

  protected show(monday: LocalDate): void {
    this.asked.set(monday);
    this.typed.set(numericDate(monday));
  }

  protected step(weeks: number): void {
    const monday = this.asked();
    if (monday) this.show(addDays(monday, 7 * weeks));
  }

  protected type(text: string): void {
    this.typed.set(text);
    const day = parseDate(text);
    if (day) this.asked.set(mondayOf(day));
  }

  protected weekday(day: number): string {
    return weekdayName(day, this.i18n.locale());
  }

  protected name(p: StaffPerson): string {
    return `${p.firstName} ${p.lastName}`;
  }

  private found(p: StaffPerson): string[] {
    return [this.name(p), this.roles(p) || this.i18n.t('staff.noLogin.add')];
  }

  protected roles(p: StaffPerson): string {
    return p.roles
      .map((r) => ROLE_KEYS[r])
      .filter((k) => k !== undefined)
      .map((k) => this.i18n.t(k))
      .join(', ');
  }

  /** "Orientierungsschule, ab 01.02.2027 anders", "ohne Login, bis 29.01.2027". */
  private meta(w: StaffWeek, monday: LocalDate): string {
    const held = w.plans.find((p) => !before(monday, p.from!))?.slots ?? [];
    // The next plan may begin in the middle of the week: its places are shown as well.
    const next = w.plans.find((p) => before(monday, p.from!));
    const slots = [...held, ...(next && before(next.from!, addDays(monday, 7)) ? next.slots : [])];
    const { siteId } = this.choice();
    const at = [
      ...new Set(
        slots
          .filter((s) => !siteId || s.siteId === siteId)
          .map((s) => placeText(this.i18n, this.places(), s.siteId, s.levelId, !siteId)),
      ),
    ];
    return [
      ...at,
      w.person!.lastDay && this.i18n.t('staff.noLogin.until', { date: numericDate(w.person!.lastDay) }),
      next &&
        this.i18n.t(!next.slots.length ? 'staff.ends' : held.length ? 'staff.next' : 'staff.begins', {
          date: numericDate(next.from),
        }),
      // Somebody without a plan stands here for her absences alone.
      !slots.length &&
        !next &&
        w.absences
          .map((a) => this.i18n.t('staff.away.days', { days: absenceText(this.i18n, a, this.places()) }))
          .join(', '),
      w.nextDay && this.i18n.t('staff.day.next', { date: numericDate(w.nextDay) }),
    ]
      .filter((t) => t)
      .join(', ');
  }
}
