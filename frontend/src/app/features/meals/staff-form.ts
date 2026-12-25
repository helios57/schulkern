import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { MealBillingMode, MealMenu } from '../../../gen/schulkern/meals/v1/meals';
import { GetMyStaffMealsResponse, StaffMeal } from '../../../gen/schulkern/meals/v1/menu';
import { I18n } from '../../core/i18n/i18n';
import { SaveNote } from '../../core/settings/save-note';
import { numericDate, parseDate, value } from '../../core/people/labels';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { modeOf } from './billing';
import { MENUS, chf, dayText, errorText, menuName, notServed, siteName } from './labels';
import { MenuApi } from './menu.api';
import { NotServed } from './not-served';
import { StaffWeekly } from './staff-weekly';

/**
 * *Essen anmelden* and *Meine Anmeldungen* (board StaffMeals; slice 3A.4, UJ-03.S9, E17): a staff member's own meal, billed to her at
 * the staff price, and a guest's, which the school pays.
 */
@Component({
  selector: 'sk-staff-form',
  imports: [Button, Field, Input, NotServed, SaveNote, StaffWeekly],
  templateUrl: './staff-form.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class StaffForm {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(MenuApi);
  protected readonly value = value;
  protected readonly menus = MENUS;

  protected readonly data = signal<GetMyStaffMealsResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly date = signal('');
  /** The site chosen; the first one until then. The list is read again at every live change, the choice stays. */
  private readonly pickedSite = signal('');
  protected readonly siteId = computed(() => this.pickedSite() || (this.data()?.rules?.sites[0]?.siteId ?? ''));
  protected readonly own = signal(true);
  protected readonly guest = signal(false);
  protected readonly ownMenu = signal(MealMenu.MEAL_MENU_STANDARD);
  protected readonly guestMenu = signal(MealMenu.MEAL_MENU_STANDARD);
  private readonly typedGuest = signal<string | undefined>(undefined);
  protected readonly guestName = computed(
    () => this.typedGuest() ?? this.i18n.t('meals.staff.guestOf', { name: this.data()?.name ?? '' }),
  );
  protected readonly busy = signal(false);
  protected readonly dateError = signal('');
  protected readonly error = signal('');
  protected readonly refused = signal(false);
  protected readonly note = signal('');
  /** What came of a cancellation, in the list where its button is. */
  protected readonly cancelNote = signal('');
  protected readonly cancelError = signal('');

  protected readonly sites = computed(() => {
    const sites = this.data()?.rules?.sites ?? [];
    return sites.length > 1 ? sites : [];
  });
  /** "Di 17.11.2026" under the date, once it can be read. */
  protected readonly weekday = computed(() => dayText(this.i18n, parseDate(this.date())));

  private readonly mode = computed(() => {
    const rules = this.data()?.rules;
    return rules ? modeOf(rules) : MealBillingMode.MEAL_BILLING_MODE_NONE;
  });
  protected readonly billed = computed(() => this.mode() !== MealBillingMode.MEAL_BILLING_MODE_NONE);
  /** What her own single meal costs; empty where Schulkern bills nothing. */
  protected readonly ownPrice = computed(() => {
    const d = this.data();
    if (!d || !this.billed()) return '';
    if (d.staffPriceRappen > 0n) return this.i18n.t('meals.staff.own.price', { price: chf(d.staffPriceRappen) });
    return this.i18n.t(d.subscriptions.length > 0 ? 'meals.extra.help.included' : 'meals.extra.help.free');
  });
  protected readonly help = computed(() => {
    const cutoff = this.data()?.rules?.cutoff ?? '';
    return this.i18n.t(
      this.mode() === MealBillingMode.MEAL_BILLING_MODE_PER_MEAL ? 'meals.staff.list.help' : 'meals.staff.list.plain',
      { cutoff },
    );
  });

  constructor() {
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
  }

  /** The newest read, and how many changes were answered: an answer from before one of them is older than the form. */
  private asked = 0;
  private changed = 0;

  private async load(): Promise<void> {
    const [n, seen] = [++this.asked, this.changed];
    try {
      const data = await this.api.mine();
      if (n !== this.asked) return;
      if (seen !== this.changed) return this.load();
      if (!this.data() && data.rules?.firstOpenDay) this.date.set(numericDate(data.rules.firstOpenDay));
      this.data.set(data);
      this.failed.set(false);
    } catch {
      if (n === this.asked) this.failed.set(true);
    }
  }

  protected pickSite(event: Event): void {
    this.pickedSite.set(value(event));
    this.clear();
  }

  protected typeGuest(event: Event): void {
    this.typedGuest.set(value(event));
  }

  protected clear(): void {
    this.dateError.set('');
    this.error.set('');
    this.refused.set(false);
    this.note.set('');
    this.cancelError.set('');
    this.cancelNote.set('');
  }

  protected menuLabel(menu: MealMenu): string {
    return menuName(this.i18n, menu);
  }

  protected title(m: StaffMeal): string {
    return m.guest ? m.name : this.i18n.t('meals.staff.mine');
  }

  protected meta(m: StaffMeal): string {
    return [
      dayText(this.i18n, m.day),
      siteName(this.data()?.rules?.sites ?? [], m.siteId),
      menuName(this.i18n, m.menu),
      m.guest && this.billed() ? this.i18n.t('meals.staff.schoolPays') : '',
      !m.guest && m.amountRappen > 0n ? chf(m.amountRappen) : '',
    ]
      .filter((part) => part !== '')
      .join(' · ');
  }

  protected async book(event: Event): Promise<void> {
    event.preventDefault();
    if (this.busy()) return;
    this.clear();
    const day = parseDate(this.date());
    if (!day) {
      this.dateError.set(this.i18n.t('meals.error.day'));
      return;
    }
    if (!this.own() && !this.guest()) {
      this.error.set(this.i18n.t('meals.staff.error.nobody'));
      return;
    }
    const none = MealMenu.MEAL_MENU_UNSPECIFIED;
    await this.run(
      () =>
        this.api.book({
          day,
          siteId: this.siteId(),
          ownMenu: this.own() ? this.ownMenu() : none,
          guestMenu: this.guest() ? this.guestMenu() : none,
          guest: this.guest() ? this.guestName().trim() : '',
        }),
      this.i18n.t('meals.staff.booked'),
    );
  }

  protected cancel(m: StaffMeal): Promise<void> {
    this.clear();
    const done = this.i18n.t('meals.staff.cancelledOf', { name: this.title(m), day: dayText(this.i18n, m.day) });
    return this.run(() => this.api.cancel(m.staffMealId), done, this.cancelNote, this.cancelError);
  }

  private async run(
    act: () => Promise<StaffMeal[]>,
    done: string,
    note = this.note,
    failed = this.error,
  ): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    try {
      const meals = await act();
      this.changed++;
      this.data.update((d) => d && { ...d, meals });
      note.set(done);
    } catch (error) {
      if (notServed(error)) this.refused.set(true);
      else failed.set(errorText(this.i18n, error));
    } finally {
      this.busy.set(false);
    }
  }
}
