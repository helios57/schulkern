import { ChangeDetectionStrategy, Component, computed, inject, input, output, signal } from '@angular/core';
import { DateDots } from '../../ui/date-input';
import {
  MealDay,
  MealDayState,
  MealLine,
  MealMenu,
  MealRules,
  MealSubscription,
  StudentMeals,
} from '../../../gen/schulkern/meals/v1/meals';
import { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { I18n } from '../../core/i18n/i18n';
import { formatPhone } from '../../core/people/contact';
import { numericDate, parseDate, value } from '../../core/people/labels';
import { SaveNote } from '../../core/settings/save-note';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import {
  MENUS,
  addDays,
  chf,
  dayMeta,
  dayText,
  duration,
  errorText,
  lineDetail,
  lineTitle,
  menuName,
  notServed,
  perWeek,
  siteName,
  toldText,
  weekdayNames,
} from './labels';
import { priceFacts, singleHelp, singleOf } from './billing';
import { MealsApi } from './meals.api';
import { NotServed } from './not-served';

/** How many of the coming meals the list shows before *Weitere Tage anzeigen*. */
const SHORT_LIST = 5;

/**
 * The lunch of one child (board MealSubscription; UJ-03.S11, E16): the single days first, because cancelling is the daily task, then
 * the subscription and what is billed. Finance and the school admin take a month back (*Kulanz*) with a reason.
 */
@Component({
  selector: 'sk-student-meals',
  imports: [DateDots, Button, Chip, Field, Icon, Input, NotServed, SaveNote],
  templateUrl: './student-meals.html',
  host: { class: 'sk-vstack' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class StudentMealsView {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(MealsApi);

  readonly student = input.required<StudentMeals>();
  readonly rules = input.required<MealRules>();
  /** Finance or the office looks at the child: she ends the subscription on any day, and the guardians are told. */
  readonly staff = input(false);
  readonly changed = output<StudentMeals>();
  /** *Abo ändern*: the page opens the form with this subscription. */
  readonly edit = output<MealSubscription>();

  protected readonly value = value;
  /** Until when single days change, for the office also after the deadline, and that a cancellation leaves the bill as it is. */
  protected readonly help = computed(() =>
    this.i18n.t(this.staff() ? 'meals.days.help.office' : 'meals.days.help', { cutoff: this.rules().cutoff }),
  );
  protected readonly singleHelp = computed(() =>
    singleHelp(this.i18n, singleOf(this.student().singleMeals, parseDate(this.extra()) ?? this.rules().firstOpenDay)),
  );
  /** The office alone enters the weekdays: a guardian reads whom to call. */
  protected readonly byOffice = computed(() => !this.staff() && this.rules().weekdaysByOffice);
  protected readonly phone = computed(() => this.rules().officePhone);
  protected readonly formatPhone = formatPhone;
  protected readonly chf = chf;
  protected readonly states = MealDayState;
  protected readonly all = signal(false);
  protected readonly busy = signal(false);
  /** What came of the last button, and where it stands: the day ("12.11.2026"), the month or 'extra'. */
  private readonly result = signal({ at: '', saved: '', failed: '' });
  /** The month that is being taken back; empty for none. */
  protected readonly waiving = signal('');
  protected readonly reason = signal('');
  protected readonly reasonMissing = signal(false);
  protected readonly message = signal('');
  protected readonly ending = signal(false);
  protected readonly lastDay = signal('');
  protected readonly endMessage = signal('');
  protected readonly endError = signal('');
  protected readonly endNote = signal('');
  protected readonly endFailed = signal('');
  /** *Abo beenden* is there while something can end: for a guardian a subscription that goes on, for staff any that has not ended. */
  protected readonly canEnd = computed(
    () => this.staff() || (this.student().mayWeekdays && this.student().endDays.length > 0),
  );
  /** The date typed for a single meal, its menu, and what is wrong with it. */
  protected readonly extra = signal('');
  protected readonly menus = MENUS;
  /** The menu chosen for a single meal; the subscription's until then, also when the lunch is read again. */
  private readonly pickedMenu = signal<MealMenu | undefined>(undefined);
  protected readonly extraMenu = computed(
    () => this.pickedMenu() ?? this.student().subscriptions[0]?.menu ?? MealMenu.MEAL_MENU_STANDARD,
  );
  protected readonly extraError = signal('');
  protected readonly refused = signal(false);
  protected readonly siteId = computed(() => this.student().subscriptions[0]?.siteId || this.student().siteId);

  private readonly coming = computed(() => this.student().days.filter((d) => d.canCancel || d.canSignIn));
  protected readonly hidden = computed(() => (this.all() ? 0 : Math.max(0, this.coming().length - SHORT_LIST)));
  protected readonly days = computed(() => {
    const last = this.hidden() > 0 ? this.coming()[SHORT_LIST - 1] : undefined;
    const list = this.student().days;
    return last ? list.slice(0, list.indexOf(last) + 1) : list;
  });

  /** What a subscription is made of, the running one and each that is planned after it. */
  protected facts(s: MealSubscription): { key: string; value: string }[] {
    const t = this.i18n;
    const site = siteName(this.rules().sites, s.siteId);
    return [
      {
        key: t.t('meals.kv.weekdays'),
        value: `${weekdayNames(t, s.weekdays)} · ${perWeek(t, s.weekdays.length)}`,
      },
      { key: t.t('meals.kv.menu'), value: menuName(t, s.menu) },
      ...(site ? [{ key: t.t('meals.site'), value: site }] : []),
      { key: t.t('meals.kv.duration'), value: duration(t, s) },
      ...priceFacts(t, this.rules(), s),
    ];
  }

  protected saved(at: string): string {
    return this.result().at === at ? this.result().saved : '';
  }

  /** What came of a day that is no longer in the list: an extra meal that was cancelled. */
  protected readonly gone = computed(() => {
    const { at, saved } = this.result();
    return at === 'extra' || at.startsWith('month ') || this.days().some((d) => this.id(d) === at) ? '' : saved;
  });

  protected failed(at: string): string {
    return this.result().at === at ? this.result().failed : '';
  }

  protected dayTitle(day: MealDay): string {
    return dayText(this.i18n, day.day);
  }

  protected id(day: MealDay): string {
    return numericDate(day.day);
  }

  protected meta(day: MealDay): string {
    return dayMeta(this.i18n, day);
  }

  protected title(line: MealLine): string {
    return lineTitle(this.i18n, line);
  }

  protected detail(line: MealLine): string {
    return lineDetail(this.i18n, line);
  }

  protected endLabel(day: LocalDate): string {
    return numericDate(day);
  }

  protected openEnd(open: boolean): void {
    this.ending.set(open);
    this.endError.set('');
    this.endFailed.set('');
    this.endMessage.set('');
    const days = this.student().endDays;
    this.lastDay.set(open && !this.staff() && days[0] ? numericDate(days[0]) : '');
  }

  /** *Abo beenden*: a guardian with the end of a month, staff on any day. */
  protected async end(): Promise<void> {
    if (this.busy()) return;
    const day = parseDate(this.lastDay());
    if (!day) {
      this.endError.set(this.i18n.t('meals.error.day'));
      return;
    }
    this.busy.set(true);
    this.endError.set('');
    this.endNote.set('');
    try {
      this.changed.emit(await this.api.end(this.student().studentId, day, this.endMessage().trim()));
      this.openEnd(false);
      this.endNote.set(this.i18n.t('meals.end.done', { day: numericDate(day) }));
    } catch (error) {
      this.endFailed.set(errorText(this.i18n, error));
    } finally {
      this.busy.set(false);
    }
  }

  /** For the office: the weekdays of the subscription on which its site serves no lunch, after a move or a new setting. */
  protected notServedText(sub: MealSubscription): string {
    if (sub.notServedWeekdays.length === 0) return '';
    const site = siteName(this.rules().sites, sub.siteId);
    const days = weekdayNames(this.i18n, sub.notServedWeekdays);
    return site
      ? this.i18n.t('meals.weekdaysNotServed.site', { days, site })
      : this.i18n.t('meals.weekdaysNotServed', { days });
  }

  /** The planned subscription whose *Anmeldung zurücknehmen* is being confirmed; empty for none. */
  protected readonly withdrawing = signal('');

  protected firstDay(sub: MealSubscription): string {
    return numericDate(sub.firstDay);
  }

  /** The subscription before the planned one ends only because of it: taken back, that one goes on. */
  protected resumes(sub: MealSubscription): boolean {
    const before = numericDate(addDays(sub.firstDay!, -1));
    return this.student().subscriptions.some((x) => numericDate(x.lastDay) === before);
  }

  protected withdraw(sub: MealSubscription): Promise<void> {
    return this.finish(
      () => this.api.withdraw(this.student().studentId, sub.subscriptionId),
      this.i18n.t('meals.withdraw.done', { day: this.firstDay(sub) }),
    );
  }

  /** *Ende aufheben*, by staff: the subscription goes on. */
  protected goOn(sub: MealSubscription): Promise<void> {
    return this.finish(
      () => this.api.goOn(this.student().studentId, sub.subscriptionId),
      this.i18n.t('meals.goOn.done', { day: numericDate(sub.endedOn) }),
    );
  }

  private async finish(act: () => Promise<StudentMeals>, done: string): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.endNote.set('');
    this.endFailed.set('');
    try {
      this.changed.emit(await act());
      this.withdrawing.set('');
      this.endNote.set(done);
    } catch (error) {
      this.endFailed.set(errorText(this.i18n, error));
    } finally {
      this.busy.set(false);
    }
  }

  protected cancel(day: MealDay): Promise<boolean> {
    return this.run(
      this.id(day),
      () => this.api.cancel(this.student().studentId, day.day!),
      this.i18n.t('meals.days.cancel.done', { day: this.dayTitle(day) }),
    );
  }

  /** *Wieder anmelden*: the meal of a cancelled day again. */
  protected signIn(day: MealDay): Promise<boolean> {
    return this.run(
      this.id(day),
      () => this.api.add(this.student().studentId, day.day!, day.menu),
      this.i18n.t('meals.extra.done', { day: this.dayTitle(day) }),
    );
  }

  protected told(names: readonly string[]): string {
    return toldText(this.i18n, names);
  }

  protected menuLabel(menu: MealMenu): string {
    return menuName(this.i18n, menu);
  }

  protected pickMenu(event: Event): void {
    this.pickedMenu.set(Number(value(event)));
  }

  protected typeExtra(event: Event): void {
    this.extra.set(value(event));
    this.extraError.set('');
    this.refused.set(false);
  }

  /** *Hinzufügen*: a single meal on the date typed. */
  protected async addExtra(event: Event): Promise<void> {
    event.preventDefault();
    if (this.busy()) return;
    const day = parseDate(this.extra());
    if (!day) {
      this.extraError.set(this.i18n.t('meals.error.day'));
      return;
    }
    this.refused.set(false);
    const done = this.i18n.t('meals.extra.done', { day: dayText(this.i18n, day) });
    if (await this.run('extra', () => this.api.add(this.student().studentId, day, this.extraMenu()), done))
      this.extra.set('');
  }

  /** *Kulanz* for a month: it goes back as a whole. Without a line the form closes. */
  protected openWaiver(line: MealLine | undefined): void {
    this.waiving.set(line ? this.monthId(line) : '');
    this.reason.set('');
    this.reasonMissing.set(false);
    this.message.set('');
  }

  protected monthId(line: MealLine): string {
    return `month ${numericDate(line.day)}`;
  }

  /** What came of taking a month back stands at its line, not at its credit. */
  protected monthNote(line: MealLine): boolean {
    const at = this.monthId(line);
    return line.flatWeekdays > 0 && line.amountRappen > 0n && (this.failed(at) || this.saved(at)) !== '';
  }

  protected async waive(line: MealLine): Promise<void> {
    const reason = this.reason().trim();
    this.reasonMissing.set(!reason);
    if (!reason) return;
    const act = () => this.api.waive(this.student().studentId, line.day!, reason, this.message().trim());
    if (await this.run(this.monthId(line), act, this.i18n.t('meals.waive.done'))) this.openWaiver(undefined);
  }

  /** Sends a command and says at the button what came of it; false when it was refused or did not reach the server. */
  private async run(at: string, act: () => Promise<StudentMeals>, saved: string): Promise<boolean> {
    if (this.busy()) return false;
    this.busy.set(true);
    this.result.set({ at, saved: '', failed: '' });
    try {
      this.changed.emit(await act());
      this.result.set({ at, saved, failed: '' });
      return true;
    } catch (error) {
      if (at === 'extra' && notServed(error)) this.refused.set(true);
      else this.result.set({ at, saved: '', failed: errorText(this.i18n, error) });
      return false;
    } finally {
      this.busy.set(false);
    }
  }
}
