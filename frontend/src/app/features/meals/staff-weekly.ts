import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  output,
  signal,
  untracked,
} from '@angular/core';
import { DateDots } from '../../ui/date-input';
import { MealMenu } from '../../../gen/schulkern/meals/v1/meals';
import { GetMyStaffMealsResponse, StaffMeal, StaffSubscription } from '../../../gen/schulkern/meals/v1/staff';
import { I18n, I18nKey } from '../../core/i18n/i18n';
import { numericDate, parseDate, value } from '../../core/people/labels';
import { SaveNote } from '../../core/settings/save-note';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import {
  MENUS,
  WEEKDAYS,
  dayText,
  errorText,
  menuName,
  notServed,
  siteName,
  weekdayName,
  weekdayNames,
} from './labels';
import { StaffApi } from './staff.api';
import { NotServed } from './not-served';
import { toggled } from './settings-form';

/** How many days the list shows before *Weitere Tage anzeigen*. */
const SHORT_LIST = 6;

/** A single day that the office signs a colleague in for. */
interface Single {
  date: string;
  menu: MealMenu;
  siteId: string;
}

interface Draft {
  weekdays: readonly number[];
  menu: MealMenu;
  siteId: string;
  first: string;
  /** The subscriptions the form was opened with: the server refuses it when somebody else has changed them since. */
  seen: string[];
}

/**
 * The weekly lunch of an adult (board StaffMeals; slice 7B.6, UJ-03.S90): her weekdays, the days she takes out of it, and the form for whoever enters the
 * weekdays. The office opens it for a colleague or for somebody of the staff plan without a login.
 */
@Component({
  selector: 'sk-staff-weekly',
  imports: [DateDots, Button, Chip, Field, Icon, Input, NotServed, SaveNote],
  templateUrl: './staff-weekly.html',
  host: { class: 'sk-ml-weekly' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class StaffWeekly {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(StaffApi);
  /** Whose lunch the office keeps; '' for her own. */
  readonly personId = input('');
  readonly closed = output<void>();

  protected readonly value = value;
  protected readonly menus = MENUS;
  protected readonly allWeekdays = WEEKDAYS;
  protected readonly data = signal<GetMyStaffMealsResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly draft = signal<Draft | undefined>(undefined);
  protected readonly single = signal<Single>({ date: '', menu: MealMenu.MEAL_MENU_STANDARD, siteId: '' });
  protected readonly singleError = signal('');
  /** On that day the chosen site serves no lunch. */
  protected readonly singleRefused = signal(false);
  protected readonly all = signal(false);
  protected readonly busy = signal(false);
  protected readonly refused = signal(false);
  protected readonly dateError = signal('');
  protected readonly note = signal('');
  protected readonly error = signal('');

  private readonly sitesOf = computed(() => this.data()?.rules?.sites ?? []);
  protected readonly sites = computed(() => (this.sitesOf().length > 1 ? this.sitesOf() : []));
  protected readonly own = computed(() => this.personId() === '');
  /** The own lunch and that of a colleague can stand on one page. */
  protected readonly titleId = computed(() => (this.own() ? 'ml-t-weekly' : 'ml-t-weekly-of'));
  protected readonly hidden = computed(() =>
    this.all() ? 0 : Math.max(0, (this.data()?.days.length ?? 0) - SHORT_LIST),
  );
  protected readonly days = computed(() => {
    const days = this.data()?.days ?? [];
    return this.all() ? days : days.slice(0, SHORT_LIST);
  });
  protected readonly lines = computed(() =>
    (this.data()?.subscriptions ?? []).map((s) => ({ id: s.subscriptionId, text: this.text(s) })),
  );

  constructor() {
    effect(() => {
      this.api.changes();
      const id = this.personId();
      untracked(() => void this.load(id));
    });
  }

  private asked = 0;
  private person = '';

  private async load(personId: string): Promise<void> {
    if (personId !== this.person) {
      // Somebody else: nothing of the one before stays, neither her days nor what was typed for her.
      this.person = personId;
      this.data.set(undefined);
      this.draft.set(undefined);
      this.single.set({ date: '', menu: MealMenu.MEAL_MENU_STANDARD, siteId: '' });
      this.clear();
    }
    const n = ++this.asked;
    try {
      const data = await this.api.mine(personId);
      if (n !== this.asked) return;
      this.data.set(data);
      this.failed.set(false);
    } catch (error) {
      console.warn('the weekly lunch did not load', error);
      if (n === this.asked) this.failed.set(true);
    }
  }

  /** "Dienstag, Donnerstag · Lernwil · Vegetarisch · ab 12.01.2027". */
  private text(s: StaffSubscription): string {
    const t = this.i18n;
    const [from, to] = [numericDate(s.firstDay), numericDate(s.lastDay)];
    return [
      weekdayNames(t, s.weekdays),
      siteName(this.sitesOf(), s.siteId),
      menuName(t, s.menu),
      s.lastDay ? t.t('meals.weekly.until', { from, to }) : t.t('meals.weekly.from', { from }),
    ]
      .filter((part) => part !== '')
      .join(' · ');
  }

  protected title(m: StaffMeal): string {
    return dayText(this.i18n, m.day);
  }

  protected menuLabel(menu: MealMenu): string {
    return menuName(this.i18n, menu);
  }

  protected dayName(weekday: number): string {
    return weekdayName(this.i18n, weekday);
  }

  protected open(): void {
    const d = this.data()!;
    const s = d.subscriptions.at(-1);
    this.clear();
    this.draft.set({
      weekdays: s?.weekdays ?? [],
      menu: s?.menu ?? MealMenu.MEAL_MENU_STANDARD,
      siteId: s?.siteId ?? this.sitesOf()[0]?.siteId ?? '',
      first: numericDate(d.rules?.firstOpenDay),
      seen: d.subscriptions.map((x) => x.subscriptionId),
    });
  }

  protected set(change: Partial<Draft>): void {
    this.clear();
    this.draft.update((d) => d && { ...d, ...change });
  }

  protected toggle(weekday: number): void {
    this.set({ weekdays: toggled(this.draft()!.weekdays, weekday) });
  }

  protected setSingle(change: Partial<Single>): void {
    this.clear();
    this.single.update((s) => ({ ...s, ...change }));
  }

  /** The site of the single day: the chosen one, else the first. */
  protected readonly singleSite = computed(() => this.single().siteId || (this.sitesOf()[0]?.siteId ?? ''));

  protected async signIn(event: Event): Promise<void> {
    event.preventDefault();
    this.clear();
    const { date, menu } = this.single();
    const day = parseDate(date);
    if (!day) return this.singleError.set(this.i18n.t('meals.error.day'));
    const booking = {
      personId: this.personId(),
      day,
      siteId: this.singleSite(),
      ownMenu: menu,
      guestMenu: MealMenu.MEAL_MENU_UNSPECIFIED,
      guest: '',
    };
    if (await this.run(() => this.api.book(booking), 'meals.staff.booked', this.singleRefused))
      this.single.update((s) => ({ ...s, date: '' }));
  }

  /** "Fr 15.01.2027 · Lernwil · Vegetarisch", of a guest with the name in front. */
  protected singleText(m: StaffMeal): string {
    return [m.guest ? m.name : '', this.title(m), siteName(this.sitesOf(), m.siteId), this.menuLabel(m.menu)]
      .filter((part) => part !== '')
      .join(' · ');
  }

  protected signOff(m: StaffMeal): Promise<boolean> {
    this.clear();
    return this.run(() => this.api.cancel(m.staffMealId, this.personId()), 'meals.weekly.without');
  }

  private clear(): void {
    this.singleError.set('');
    this.singleRefused.set(false);
    this.refused.set(false);
    this.dateError.set('');
    this.error.set('');
    this.note.set('');
  }

  protected async save(event: Event): Promise<void> {
    event.preventDefault();
    const d = this.draft();
    if (!d) return;
    this.clear();
    const firstDay = parseDate(d.first);
    if (!firstDay) return this.dateError.set(this.i18n.t('meals.error.first_day'));
    if (d.weekdays.length === 0 && d.seen.length === 0) return this.error.set(this.i18n.t('meals.error.weekdays'));
    const { menu, siteId, seen } = d;
    const lunch = { personId: this.personId(), weekdays: [...d.weekdays], menu, siteId, firstDay };
    const act = () => this.api.saveWeekly({ ...lunch, seenSubscriptionIds: seen });
    if (await this.run(act, 'meals.weekly.saved')) this.draft.set(undefined);
  }

  protected without(m: StaffMeal): Promise<boolean> {
    this.clear();
    return this.run(() => this.api.without(this.personId(), m.day!), 'meals.weekly.without');
  }

  protected again(m: StaffMeal): Promise<boolean> {
    this.clear();
    const act = () =>
      this.api.book({
        personId: this.personId(),
        day: m.day!,
        siteId: m.siteId,
        ownMenu: m.menu,
        guestMenu: MealMenu.MEAL_MENU_UNSPECIFIED,
        guest: '',
      });
    return this.run(act, 'meals.weekly.again');
  }

  /** Sends a command and says what came of it; a person opened meanwhile hears nothing of it. */
  private async run(act: () => Promise<unknown>, done: I18nKey, refused = this.refused): Promise<boolean> {
    if (this.busy()) return false;
    this.busy.set(true);
    const person = this.personId();
    try {
      await act();
      if (person !== this.personId()) return false;
      this.note.set(this.i18n.t(done));
      await this.load(person);
      return true;
    } catch (error) {
      if (person !== this.personId()) return false;
      if (notServed(error)) refused.set(true);
      else this.error.set(errorText(this.i18n, error));
      return false;
    } finally {
      this.busy.set(false);
    }
  }
}
