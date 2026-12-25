import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  linkedSignal,
  output,
  signal,
  untracked,
} from '@angular/core';
import { DateDots } from '../../ui/date-input';
import {
  MealBillingMode,
  MealMenu,
  MealPeriod,
  MealPlan,
  MealRules,
  MealSubscription,
  StudentMeals,
} from '../../../gen/schulkern/meals/v1/meals';
import { I18n } from '../../core/i18n/i18n';
import { numericDate, parseDate, value } from '../../core/people/labels';
import { SaveNote } from '../../core/settings/save-note';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import {
  MENUS,
  WEEKDAYS,
  addDays,
  chf,
  errorText,
  laterDay,
  menuName,
  monthYear,
  notServed,
  ordinal,
  parsePercent,
  percent,
  perWeek,
  periodName,
  siteOf,
  toldText,
  weekdayName,
  weekdayNames,
} from './labels';
import { modeOf } from './billing';
import { MealsApi } from './meals.api';
import { NotServed } from './not-served';

/**
 * Subscribing a child to lunch, or changing her subscription from a day on (board MealSubscription, state *anmelden*; UJ-03.S11,
 * S12, E12): weekdays, menu, first day and billing period, by staff also the site.
 * The server says what the subscription would cost before it is saved.
 */
@Component({
  selector: 'sk-meal-form',
  imports: [DateDots, Button, Field, Icon, Input, NotServed, SaveNote],
  templateUrl: './meal-form.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class MealForm {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(MealsApi);

  readonly student = input.required<StudentMeals>();
  readonly rules = input.required<MealRules>();
  /** Finance or the office fills it in: the guardians are told. */
  readonly staff = input(false);
  /** Finance or the school admin: she may set a reduction. */
  readonly reduces = input(false);
  /** The subscription to change; none to subscribe. */
  readonly subscription = input<MealSubscription | undefined>(undefined);
  readonly saved = output<StudentMeals>();
  readonly cancelled = output<void>();

  protected readonly allWeekdays = WEEKDAYS;
  protected readonly menus = MENUS;
  protected readonly value = value;

  private readonly studentId = computed(() => this.student().studentId);
  /**
   * What the form was opened with. The page reads the lunch again at every live change, with new objects: the form of a child stays as it
   * was opened and typed. The subscription's ID is its version, since a change ends it and starts another: the server refuses to change one
   * that somebody else has replaced meanwhile.
   */
  private readonly opened = linkedSignal({
    source: this.studentId,
    computation: () =>
      untracked(() => {
        const own = this.subscription();
        return {
          own,
          siteId: own?.siteId ?? this.student().siteId,
          first: numericDate(laterDay(this.rules().firstOpenDay!, own?.firstDay)),
          // A guardian's change of a subscription that runs keeps the meals of its billing period.
          runs: !!own?.firstDay && ordinal(own.firstDay) < ordinal(this.rules().firstOpenDay!),
          period: own?.period ?? this.rules().periods[0] ?? MealPeriod.MEAL_PERIOD_UNSPECIFIED,
        };
      }),
  });
  protected readonly weekdays = linkedSignal<readonly number[]>(() => this.opened().own?.weekdays ?? []);
  protected readonly menu = linkedSignal(() => this.opened().own?.menu ?? MealMenu.MEAL_MENU_STANDARD);
  protected readonly siteId = linkedSignal(() => this.opened().siteId);
  protected readonly first = linkedSignal(() => this.opened().first);
  protected readonly period = linkedSignal(() => this.opened().period);
  protected readonly message = signal('');
  /** The reduction in percent as typed, and its reason. */
  protected readonly discount = linkedSignal(() => {
    const n = this.opened().own?.discountHundredths ?? 0;
    return n > 0 ? percent(n).replace(' %', '') : '';
  });
  protected readonly discountReason = linkedSignal(() => this.opened().own?.discountReason ?? '');
  protected readonly discountError = signal('');
  protected readonly reasonError = signal('');
  protected readonly busy = signal(false);
  protected readonly error = signal('');
  protected readonly cost = signal('');
  /** The server refused a weekday the site does not serve. */
  protected readonly refused = signal(false);
  /** The periods to choose from: those the school offers, and the one the subscription has. */
  protected readonly periods = computed(() => {
    const own = this.opened().own?.period;
    const offered = this.rules().periods;
    return own === undefined || offered.includes(own) ? offered : [...offered, own];
  });
  protected readonly sites = computed(() => (this.staff() && this.rules().sites.length > 1 ? this.rules().sites : []));
  protected readonly keepsMeals = computed(
    () => !this.staff() && this.opened().runs && this.mayWeekdays() && this.perMeal(),
  );
  /** Where the office alone enters the weekdays, a guardian chooses the menu. */
  protected readonly mayWeekdays = computed(() => this.student().mayWeekdays);
  protected readonly perMeal = computed(() => modeOf(this.rules()) === MealBillingMode.MEAL_BILLING_MODE_PER_MEAL);
  /** The day before the subscription that is planned after this change: it holds until then. */
  protected readonly until = computed(() => {
    const first = parseDate(this.first());
    if (!first) return '';
    const next = this.student().subscriptions.find(
      (s) => s.subscriptionId !== this.opened().own?.subscriptionId && ordinal(s.firstDay!) > ordinal(first),
    );
    return next ? numericDate(addDays(next.firstDay!, -1)) : '';
  });
  private readonly served = computed(() => siteOf(this.rules().sites, this.siteId())?.weekdays ?? []);

  /** What the form holds; undefined while a weekday or the first day is missing. */
  private readonly plan = computed<MealPlan | undefined>(() => {
    const firstDay = parseDate(this.first());
    if (!firstDay || this.weekdays().length === 0) return undefined;
    return {
      weekdays: [...this.weekdays()],
      menu: this.menu(),
      period: this.period(),
      firstDay,
      siteId: this.siteId(),
      ...this.reduction(),
    };
  });
  /** The reduction of the plan; one that cannot be read or has no reason yet counts as none until it is saved. */
  private readonly reduction = computed(() => {
    const discountHundredths = (this.reduces() ? parsePercent(this.discount()) : 0) ?? 0;
    const discountReason = this.discountReason().trim();
    return discountHundredths > 0 && discountReason
      ? { discountHundredths, discountReason }
      : { discountHundredths: 0, discountReason: '' };
  });
  private asked = 0;

  constructor() {
    effect(() => {
      const plan = this.plan();
      const id = this.studentId();
      untracked(() => void this.quote(id, plan));
    });
  }

  /** Asks what the plan costs; of two answers the one to the later question counts. */
  private async quote(studentId: string, plan: MealPlan | undefined): Promise<void> {
    const n = ++this.asked;
    this.error.set('');
    this.refused.set(false);
    this.cost.set('');
    if (!plan) return;
    const week = perWeek(this.i18n, plan.weekdays.length);
    try {
      const q = await this.api.quote(studentId, plan, this.opened().own?.subscriptionId ?? '');
      if (n !== this.asked) return;
      if (!this.staff() && !this.student().showsBilling) {
        // What it costs is for who pays it: this guardian reads the meals only.
        this.cost.set(week);
        return;
      }
      const flat = q.flatFrom
        ? [
            this.i18n.t('meals.form.flat', {
              price: chf(q.flatRappen),
              month: monthYear(this.i18n, q.flatFrom),
            }),
          ]
        : [];
      if (q.lines.length === 0) {
        this.cost.set([week, ...flat].join(' · '));
        return;
      }
      const total = this.i18n.t('meals.form.cost', {
        period: periodName(this.i18n, plan.period),
        n: q.meals,
        price: chf(this.rules().priceRappen),
        total: chf(q.lines.reduce((sum, l) => sum + BigInt(l.quantity) * l.unitRappen, 0n)),
      });
      const parts = [week, total];
      const full = q.lines.reduce((sum, l) => sum + l.quantityFull, 0);
      if (full > 0) parts.splice(1, 0, this.i18n.t('meals.line.part', { n: q.meals, m: full }));
      // Also the reduction the subscription has already, which the guardian does not type.
      const discount = Math.max(0, ...q.lines.map((l) => l.discountHundredths));
      if (discount > 0) {
        const reduced = percent(discount);
        parts.push(this.i18n.t('meals.form.reduced', { percent: reduced, total: chf(q.totalRappen) }));
      }
      this.cost.set([...parts, ...flat].join(' · '));
    } catch (error) {
      if (n === this.asked) this.fail(error);
    }
  }

  private fail(error: unknown): void {
    if (notServed(error)) this.refused.set(true);
    else this.error.set(errorText(this.i18n, error));
  }

  protected isServed(weekday: number): boolean {
    return this.served().includes(weekday);
  }

  protected toggle(weekday: number): void {
    this.weekdays.update((list) =>
      list.includes(weekday) ? list.filter((d) => d !== weekday) : [...list, weekday].sort((a, b) => a - b),
    );
  }

  protected chosen(): string {
    return weekdayNames(this.i18n, this.weekdays());
  }

  protected dayName(weekday: number): string {
    return weekdayName(this.i18n, weekday);
  }

  protected told(names: readonly string[]): string {
    return toldText(this.i18n, names);
  }

  protected menuLabel(menu: MealMenu): string {
    return menuName(this.i18n, menu);
  }

  protected periodLabel(period: MealPeriod): string {
    return periodName(this.i18n, period);
  }

  protected pickPeriod(event: Event): void {
    this.period.set(Number(value(event)));
  }

  /** The reduction is a percentage from 0 to 100, and one above 0 has a reason (UJ-03.E14). */
  private checkReduction(): boolean {
    const n = this.reduces() ? parsePercent(this.discount()) : 0;
    this.discountError.set(n === undefined ? this.i18n.t('meals.error.discount') : '');
    this.reasonError.set(n && !this.discountReason().trim() ? this.i18n.t('meals.reason.missing') : '');
    return !this.discountError() && !this.reasonError();
  }

  protected async save(event: Event): Promise<void> {
    event.preventDefault();
    if (this.busy()) return;
    if (!this.checkReduction()) return;
    const plan = this.plan();
    if (!plan) {
      this.error.set(this.i18n.t(this.weekdays().length === 0 ? 'meals.error.weekdays' : 'meals.error.first_day'));
      return;
    }
    this.busy.set(true);
    try {
      const id = this.student().studentId;
      const message = this.message().trim();
      const old = this.opened().own;
      this.saved.emit(
        old
          ? await this.api.change(id, old.subscriptionId, plan, message)
          : await this.api.subscribe(id, plan, message),
      );
    } catch (error) {
      this.fail(error);
    } finally {
      this.busy.set(false);
    }
  }
}
