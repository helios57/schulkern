import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { MealBillingMode } from '../../../gen/schulkern/meals/v1/meals';
import { GetStaffMealOverviewResponse, StaffMeal, StaffMealPerson } from '../../../gen/schulkern/meals/v1/menu';
import { PeopleSearch } from '../../core/lists/people-search';
import { ListSearch } from '../../core/lists/search';
import { I18n } from '../../core/i18n/i18n';
import { mealStaffView } from '../../core/people/office';
import { numericDate, parseDate, value } from '../../core/people/labels';
import { SessionStore } from '../../core/rpc/session.store';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { chf, dayText, menuName, monthYear, shortNames, siteName } from './labels';
import { MealsTabs } from './meals-tabs';
import { MenuApi } from './menu.api';
import { StaffForm } from './staff-form';
import { StaffWeekly } from './staff-weekly';

/**
 * The staff and guest meals (board StaffMeals; slice 3A.4, UJ-03.S9, E17): every staff member books for herself and a guest; finance and the
 * office have the overview of a month above the same form.
 */
@Component({
  selector: 'sk-staff-meals-page',
  imports: [Chip, Field, Input, MealsTabs, PeopleSearch, StaffForm, StaffWeekly],
  templateUrl: './staff.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class StaffMealsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(MenuApi);
  private readonly session = inject(SessionStore);
  protected readonly value = value;
  protected readonly chf = chf;
  protected readonly overview = computed(() => mealStaffView(this.session.view()));

  protected readonly data = signal<GetStaffMealOverviewResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly site = signal('');
  private readonly month = signal<LocalDate | undefined>(undefined);
  protected readonly sites = computed(() => {
    const sites = this.data()?.sites ?? [];
    return sites.length > 1 ? sites : [];
  });
  protected readonly empty = computed(() => {
    const name = this.site() ? siteName(this.sites(), this.site()) : '';
    return name ? this.i18n.t('meals.staff.empty.site', { site: name }) : this.i18n.t('meals.staff.empty');
  });
  /** The person whose weekly lunch is open. */
  protected readonly person = signal('');
  private readonly people = computed(() => this.data()?.people ?? []);
  protected readonly eaters = computed(() => this.people().filter((p) => p.subscriptions.length > 0));
  protected readonly search = new ListSearch();
  protected readonly found = computed(() => this.search.find(this.eaters(), (p) => [p.name]));
  protected readonly others = computed(() => this.people().filter((p) => p.subscriptions.length === 0));
  protected readonly priced = computed(() => this.data()?.billing !== MealBillingMode.MEAL_BILLING_MODE_NONE);

  /** "Di, Do · Lernwil · Vegetarisch". */
  protected weekly(p: StaffMealPerson): string {
    const one = (s: StaffMealPerson['subscriptions'][number]) =>
      [shortNames(this.i18n, s.weekdays), siteName(this.sites(), s.siteId), menuName(this.i18n, s.menu)]
        .filter((part) => part !== '')
        .join(' · ');
    return p.subscriptions.map(one).join('; ');
  }

  /** What the weekly lunch costs in the month shown; empty for nothing. */
  protected costs(p: StaffMealPerson): string {
    return p.amountRappen === 0n ? '' : chf(p.amountRappen);
  }

  private asked = 0;

  constructor() {
    effect(() => {
      this.api.changes();
      const month = this.month();
      const site = this.site();
      if (this.overview()) untracked(() => void this.load(month, site));
    });
  }

  private async load(month: LocalDate | undefined, site: string): Promise<void> {
    const n = ++this.asked;
    try {
      const data = await this.api.overview(month, site);
      if (n !== this.asked) return;
      this.data.set(data);
      this.failed.set(false);
    } catch {
      if (n === this.asked) this.failed.set(true);
    }
  }

  protected id(day: LocalDate | undefined): string {
    return numericDate(day);
  }

  protected monthLabel(month: LocalDate): string {
    return monthYear(this.i18n, month);
  }

  protected pickMonth(event: Event): void {
    this.month.set(parseDate(value(event)));
  }

  protected day(m: StaffMeal): string {
    return dayText(this.i18n, m.day);
  }

  protected menu(m: StaffMeal): string {
    return menuName(this.i18n, m.menu);
  }

  protected siteOf(m: StaffMeal): string {
    return siteName(this.sites(), m.siteId);
  }

  protected payer(m: StaffMeal): string {
    return m.costCentre ? this.i18n.t('meals.staff.costCentre', { name: m.costCentre }) : m.payer;
  }
}
