import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { ListStaffPlansResponse, StaffPerson, StaffWeek } from '../../../gen/schulkern/core/v1/staff_plan';
import { Button } from '../../ui/button';
import { DateDots } from '../../ui/date-input';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { WEEKDAYS, weekdayName } from '../format/weekdays';
import { I18n } from '../i18n/i18n';
import { PeopleTabs } from '../lists/people-tabs';
import { PlaceFilter } from '../lists/place-filter';
import { numericDate, parseDate, value } from '../people/labels';
import { ROLE_KEYS } from '../shell/shell';
import { SessionStore } from '../rpc/session.store';
import { StaffApi } from './staff.api';
import { addDays, before, belongs, cellText, count, mondayOf, onDay, partsOf, placeText } from './week';

/**
 * *Einsatzplan* (board StaffPlan; UJ-09.S80, S94): the week of a site, one row per adult with the parts of each weekday, how many are there per
 * part, who has no plan yet and whose time has ended. It follows every change (live).
 */
@Component({
  selector: 'sk-staff-plan-page',
  imports: [Button, DateDots, Field, Icon, Input, PeopleTabs, PlaceFilter, RouterLink],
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
  protected readonly days = WEEKDAYS;

  protected readonly monday = signal<LocalDate | undefined>(undefined);
  /** The date field as typed; it takes any day and shows its week. */
  protected readonly typed = signal('');
  protected readonly answer = signal<ListStaffPlansResponse | null>(null);
  protected readonly failed = signal(false);
  protected readonly choice = this.api.choice;

  protected readonly places = computed(() => this.answer()?.places ?? { sites: [], levels: [], hasMidday: false });
  protected readonly parts = computed(() => partsOf(this.places()));
  /** The levels that somebody of the plan has at a site. */
  protected readonly pairs = computed(() =>
    (this.answer()?.weeks ?? []).flatMap((w) => [...w.presences, ...w.plans.flatMap((p) => p.slots)]),
  );
  private readonly weeks = computed(() => this.answer()?.weeks ?? []);
  protected readonly rows = computed(() => {
    const [monday, places, { siteId, levelId }] = [this.monday(), this.places(), this.choice()];
    if (!monday) return [];
    return this.weeks()
      .filter((w) => belongs(w, siteId, levelId))
      .map((w) => ({
        id: w.person!.id,
        name: this.name(w.person!),
        meta: this.meta(w),
        cells: this.days.map(
          (d) => cellText(this.i18n, places, onDay(w, monday, d - 1), siteId) || this.i18n.t('staff.free'),
        ),
      }));
  });
  /** "V 3 · M 3 · N 1" per weekday. */
  protected readonly totals = computed(() => {
    const [monday, { siteId, levelId }] = [this.monday(), this.choice()];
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
      if (today && !untracked(this.monday)) this.show(mondayOf(today));
    });
    effect(() => {
      this.api.changes();
      const monday = this.monday();
      if (monday) void untracked(() => this.load(monday));
    });
  }

  private latest = 0;
  private async load(monday: LocalDate): Promise<void> {
    const call = ++this.latest;
    try {
      const answer = await this.api.plans(monday);
      if (call !== this.latest) return;
      this.answer.set(answer);
      this.failed.set(false);
    } catch (error) {
      console.warn('the staff plan did not load', error);
      if (call === this.latest) this.failed.set(true);
    }
  }

  protected show(monday: LocalDate): void {
    this.monday.set(monday);
    this.typed.set(numericDate(monday));
  }

  protected step(weeks: number): void {
    const monday = this.monday();
    if (monday) this.show(addDays(monday, 7 * weeks));
  }

  protected type(text: string): void {
    this.typed.set(text);
    const day = parseDate(text);
    if (day) this.monday.set(mondayOf(day));
  }

  protected weekday(day: number): string {
    return weekdayName(day, this.i18n.locale());
  }

  protected name(p: StaffPerson): string {
    return `${p.firstName} ${p.lastName}`;
  }

  protected roles(p: StaffPerson): string {
    return p.roles
      .map((r) => ROLE_KEYS[r])
      .filter((k) => k !== undefined)
      .map((k) => this.i18n.t(k))
      .join(', ');
  }

  /** "Orientierungsschule, ab 01.02.2027 anders", "ohne Login, bis 29.01.2027". */
  private meta(w: StaffWeek): string {
    const monday = this.monday()!;
    const slots = w.plans.find((p) => !before(monday, p.from!))?.slots ?? [];
    const { siteId } = this.choice();
    const at = [
      ...new Set(
        slots
          .filter((s) => !siteId || s.siteId === siteId)
          .map((s) => placeText(this.i18n, this.places(), s.siteId, s.levelId, !siteId)),
      ),
    ];
    const next = w.plans.find((p) => before(addDays(monday, 6), p.from!));
    return [
      ...at,
      w.person!.lastDay && this.i18n.t('staff.noLogin.until', { date: numericDate(w.person!.lastDay) }),
      next && this.i18n.t(next.slots.length ? 'staff.next' : 'staff.ends', { date: numericDate(next.from) }),
    ]
      .filter((t) => t)
      .join(', ');
  }
}
