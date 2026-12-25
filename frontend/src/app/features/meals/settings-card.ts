import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import {
  MealBilling,
  MealBillingMode,
  MealPeriod,
  MealSettings,
  MealSite,
  MealWeekdaysBy,
} from '../../../gen/schulkern/meals/v1/meals';
import { I18n } from '../../core/i18n/i18n';
import { cardTexts } from '../../core/lazy-card';
import { zurichTime } from '../../core/format/zurich-time';
import { numericDate, value } from '../../core/people/labels';
import { SaveNote } from '../../core/settings/save-note';
import { DateDots } from '../../ui/date-input';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { WEEKDAYS, chf, errorText, monthYear, periodName, shortNames, weekdayName, weekdayNames } from './labels';
import { MealsApi } from './meals.api';
import { mealsDictionary } from './meals.i18n';
import { RateDraft, SettingsDraft, checkDraft, draftOf, toggled } from './settings-form';

const PERIODS: readonly MealPeriod[] = [
  MealPeriod.MEAL_PERIOD_YEAR,
  MealPeriod.MEAL_PERIOD_UNTIL_CHRISTMAS,
  MealPeriod.MEAL_PERIOD_UNTIL_EASTER,
  MealPeriod.MEAL_PERIOD_MONTH,
  MealPeriod.MEAL_PERIOD_QUARTER,
];

const MODES = [
  { id: MealBillingMode.MEAL_BILLING_MODE_PER_MEAL, key: 'meals.set.mode.meal' },
  { id: MealBillingMode.MEAL_BILLING_MODE_FLAT, key: 'meals.set.mode.flat' },
  { id: MealBillingMode.MEAL_BILLING_MODE_NONE, key: 'meals.set.mode.none' },
] as const;

const ENTERED_BY = [
  { id: MealWeekdaysBy.MEAL_WEEKDAYS_BY_FAMILY, key: 'meals.set.by.family' },
  { id: MealWeekdaysBy.MEAL_WEEKDAYS_BY_OFFICE, key: 'meals.set.by.office' },
] as const;

/** How many months ahead the billing can change. */
const MONTHS = 12;

/**
 * *Mittagstisch* in the school settings (board SettingsSchool; slice 3A.2, UJ-03.S12, E12): the prices, the cutoff, the billing
 * periods, the cost centre and the meal weekdays per site. The settings page loads this card only while the feature is on.
 */
@Component({
  selector: 'sk-meal-settings-card',
  imports: [DateDots, RouterLink, Button, Field, Icon, Input, SaveNote],
  providers: [MealsApi],
  templateUrl: './settings-card.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class MealSettingsCard {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(MealsApi);
  protected readonly value = value;
  protected readonly allPeriods = PERIODS;
  protected readonly allWeekdays = WEEKDAYS;
  protected readonly modes = MODES;
  protected readonly enteredBy = ENTERED_BY;
  protected readonly Mode = MealBillingMode;
  /** The months from which the billing can change: the coming ones, and the planned one. */
  protected readonly months = computed(() => {
    const next = this.settings()?.nextMonth;
    if (!next) return [];
    return Array.from({ length: MONTHS }, (_, n) => {
      const m = next.year * 12 + next.month - 1 + n;
      const day = { year: Math.floor(m / 12), month: (m % 12) + 1, day: 1 };
      return { id: numericDate(day), text: monthYear(this.i18n, day) };
    });
  });

  protected readonly ready = cardTexts(['meals', mealsDictionary]);
  protected readonly failed = signal(false);
  protected readonly settings = signal<MealSettings | undefined>(undefined);
  protected readonly draft = signal<SettingsDraft | undefined>(undefined);
  protected readonly tried = signal(false);
  protected readonly saving = signal(false);
  protected readonly error = signal('');
  protected readonly saved = signal('');
  /** Someone else saved since the form was opened. */
  protected readonly stale = signal(false);

  protected readonly errors = computed(() => {
    const d = this.draft();
    return d && this.tried() ? checkDraft(d).errors : {};
  });
  /** An entry of the form is wrong: *Zur Eingabe* goes there. */
  protected readonly wrong = computed(() => Object.keys(this.errors()).length > 0);
  protected readonly unsaved = computed(() =>
    this.wrong() ? this.i18n.t('meals.set.error.entry') : this.draft() ? this.error() : '',
  );

  protected readonly facts = computed(() => {
    const s = this.settings();
    if (!s) return [];
    const t = this.i18n;
    return [
      { key: t.t('meals.set.price'), value: chf(s.priceRappen) },
      { key: t.t('meals.set.staffPrice'), value: chf(s.staffPriceRappen) },
      { key: t.t('meals.set.cutoff'), value: s.cutoff },
      {
        key: t.t('meals.set.by'),
        value: t.t(
          s.weekdaysBy === MealWeekdaysBy.MEAL_WEEKDAYS_BY_OFFICE ? 'meals.set.by.office' : 'meals.set.by.family',
        ),
      },
      { key: t.t('meals.set.mode'), value: this.billingText(s.billing) },
      { key: t.t('meals.set.periods'), value: s.periods.map((p) => periodName(t, p)).join(', ') },
      { key: t.t('meals.set.costCentre'), value: s.costCentre },
      ...s.sites.map((x) => ({
        key: this.siteTitle(x),
        value: weekdayNames(t, x.weekdays) || t.t('meals.set.noDays'),
      })),
      ...(s.validFrom ? [{ key: t.t('meals.set.from'), value: numericDate(s.validFrom) }] : []),
    ];
  });

  constructor() {
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
  }

  /** Counts the loads: only the answer of the last one is shown. */
  private loads = 0;

  private async load(): Promise<void> {
    const mine = ++this.loads;
    try {
      const settings = await this.api.settings();
      if (mine !== this.loads) return;
      this.settings.set(settings);
      this.failed.set(false);
    } catch {
      if (mine === this.loads) this.failed.set(true);
    }
  }

  /** "Pauschale pro Monat ab Februar 2027: CHF 40.00, CHF 75.00, …". */
  private billingText(b: MealBilling | undefined): string {
    const mode = this.i18n.t(MODES.find((m) => m.id === b?.mode)?.key ?? 'meals.set.mode.meal');
    const from = b?.validFrom
      ? ` ${this.i18n.t('meals.set.mode.from', { month: monthYear(this.i18n, b.validFrom) })}`
      : '';
    const rates = (b?.rates ?? []).filter((r) => r.weekdays > 0).map((r) => chf(r.priceRappen));
    return `${mode}${from}${rates.length > 0 ? `: ${rates.join(', ')}` : ''}`;
  }

  protected rateLabel(weekdays: number): string {
    if (weekdays === 0) return this.i18n.t('meals.set.rate.single');
    return this.i18n.t(weekdays === 1 ? 'meals.flatDays.one' : 'meals.flatDays.many', { n: weekdays });
  }

  /** The name of an entry of the amounts: its row and its column. */
  protected entryLabel(weekdays: number, staff: boolean): string {
    const column = this.i18n.t(staff ? 'meals.set.rate.staff' : 'meals.set.rate.pupil');
    return `${this.rateLabel(weekdays)}, ${column}`;
  }

  protected setRate(weekdays: number, change: Partial<RateDraft>): void {
    this.set({ rates: this.draft()!.rates.map((r, n) => (n === weekdays ? { ...r, ...change } : r)) });
  }

  protected siteTitle(site: MealSite): string {
    return (this.settings()?.sites.length ?? 0) > 1
      ? this.i18n.t('meals.set.days.site', { site: site.name })
      : this.i18n.t('meals.set.days');
  }

  protected periodLabel(period: MealPeriod): string {
    return periodName(this.i18n, period);
  }

  protected dayName(weekday: number): string {
    return weekdayName(this.i18n, weekday);
  }

  protected dayShort(weekday: number): string {
    return shortNames(this.i18n, [weekday]);
  }

  protected open(): void {
    const s = this.settings();
    if (!s) return;
    this.tried.set(false);
    this.error.set('');
    this.saved.set('');
    this.draft.set(draftOf(s));
  }

  protected close(): void {
    this.draft.set(undefined);
    this.stale.set(false);
    this.error.set('');
  }

  /** *Neuen Stand laden*: the values someone else saved replace what was typed. */
  protected async reload(): Promise<void> {
    await this.load();
    this.stale.set(false);
    this.open();
  }

  protected set(change: Partial<SettingsDraft>): void {
    this.draft.update((d) => d && { ...d, ...change });
  }

  protected togglePeriod(period: MealPeriod): void {
    this.set({ periods: toggled(this.draft()!.periods, period) });
  }

  protected toggleDay(site: MealSite, weekday: number): void {
    this.set({
      sites: this.draft()!.sites.map((s) =>
        s.siteId === site.siteId ? { ...s, weekdays: toggled(s.weekdays, weekday) } : s,
      ),
    });
  }

  protected async save(event: Event): Promise<void> {
    event.preventDefault();
    const d = this.draft();
    if (!d || this.saving()) return;
    this.tried.set(true);
    const { settings, validFrom, billingFrom } = checkDraft(d);
    if (!settings) return;
    this.saving.set(true);
    this.error.set('');
    try {
      const answer = await this.api.saveSettings(settings, validFrom, billingFrom);
      this.settings.set(answer.settings);
      this.draft.set(undefined);
      const time = answer.savedAt ? zurichTime(answer.savedAt.toISOString()) : '';
      this.saved.set(this.i18n.t('meals.set.savedAt', { time }));
    } catch (error) {
      // Someone else saved meanwhile: what was typed stays, and the text says what to do.
      const stale = error instanceof GrpcError && error.code === GrpcStatus.ABORTED;
      this.stale.set(stale);
      this.error.set(stale ? this.i18n.t('meals.set.error.stale') : errorText(this.i18n, error));
    } finally {
      this.saving.set(false);
    }
  }
}
