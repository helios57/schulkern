import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import {
  GetStudentMealsResponse,
  ListMealSubscriptionsResponse,
  MealStudent,
  MealSubscription,
  MealSubscriptionRow,
  StudentMeals,
} from '../../../gen/schulkern/meals/v1/meals';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { PeopleSearch } from '../../core/lists/people-search';
import { ListSearch } from '../../core/lists/search';
import { I18n } from '../../core/i18n/i18n';
import { checked, value } from '../../core/people/labels';
import { SessionStore } from '../../core/rpc/session.store';
import { SaveNote } from '../../core/settings/save-note';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { menuName, perWeek, percent, periodName, shortNames, siteName } from './labels';
import { MealForm } from './meal-form';
import { MealsApi } from './meals.api';
import { MealsTabs } from './meals-tabs';
import { StudentMealsView } from './student-meals';

/**
 * *Mittagstisch* of finance and the office (board MealSubscription, states *Finanzen*; UJ-03.S11, E16): the list of the subscriptions
 * and the lunch of the child picked. On the phone one of the two at a time.
 */
@Component({
  selector: 'sk-office-meals-page',
  imports: [Button, Chip, Field, Icon, Input, MealForm, MealsTabs, PeopleSearch, SaveNote, StudentMealsView],
  templateUrl: './office.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class OfficeMealsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(MealsApi);
  private readonly session = inject(SessionStore);
  /** Finance and the school admin set reductions; the secretary does not (PROFILES §3). */
  protected readonly reduces = computed(() => this.session.view() !== Role.ROLE_SECRETARY);
  protected readonly value = value;
  protected readonly checked = checked;

  protected readonly list = signal<ListMealSubscriptionsResponse | undefined>(undefined);
  private readonly all = computed(() => this.list()?.rows ?? []);
  protected readonly detail = signal<GetStudentMealsResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly picked = signal('');
  protected readonly search = new ListSearch();
  /** The site the list is limited to; empty for all. */
  protected readonly site = signal('');
  /** *Nur «Wochentage bestätigen»* (slice 3A.7), on offer while there is such a subscription. */
  protected readonly onlyOpen = signal(false);
  protected readonly someOpen = computed(() => this.all().some((r) => r.subscription?.weekdaysUnconfirmed));
  protected readonly form = signal(false);
  /** The subscription the form changes; none to subscribe. */
  protected readonly editing = signal<MealSubscription | undefined>(undefined);
  protected readonly saved = signal('');
  /** The child picked, as a list of one: another child gets a view of her own, with nothing typed for the one before. */
  protected readonly shown = computed(() => [this.detail()].filter((d) => d !== undefined));
  /** *Kind anmelden*: the student is being chosen, among those without a subscription. */
  protected readonly adding = signal(false);
  private readonly students = signal<readonly MealStudent[]>([]);
  protected readonly free = computed(() => {
    const taken = new Set(this.all().map((r) => r.studentId));
    return this.students().filter((s) => !taken.has(s.studentId));
  });
  protected readonly sites = computed(() => {
    const sites = this.list()?.rules?.sites ?? [];
    return sites.length > 1 ? sites : [];
  });

  protected readonly placed = computed(() => {
    const site = this.site();
    const open = this.onlyOpen() && this.someOpen();
    return this.all().filter(
      (r) => (!site || r.subscription?.siteId === site) && (!open || r.subscription?.weekdaysUnconfirmed),
    );
  });
  protected readonly rows = computed(() => this.search.find(this.placed(), (r) => [this.name(r), r.className]));
  protected readonly title = computed(() => {
    const n = this.rows().length;
    return this.i18n.t(n === 1 ? 'meals.list.one' : 'meals.list.many', { n });
  });

  constructor() {
    effect(() => {
      this.api.changes();
      untracked(() => void this.loadList());
    });
    effect(() => {
      this.api.changes();
      const id = this.picked();
      untracked(() => void this.loadDetail(id));
    });
  }

  /** The newest read of the list and of the detail: an answer to an older one is not shown. */
  private listed = 0;
  private read = 0;
  /** How many changes of the detail were answered: a read from before one of them is asked again. */
  private changed = 0;

  private async loadList(): Promise<void> {
    const n = ++this.listed;
    try {
      const list = await this.api.subscriptions();
      if (n !== this.listed) return;
      this.list.set(list);
      this.failed.set(false);
    } catch {
      if (n === this.listed) this.failed.set(true);
    }
  }

  private async loadDetail(id: string): Promise<void> {
    const [n, seen] = [++this.read, this.changed];
    if (!id) {
      this.detail.set(undefined);
      return;
    }
    try {
      const d = await this.api.student(id);
      if (n !== this.read) return;
      if (seen !== this.changed) return this.loadDetail(id);
      this.detail.set(d);
      this.failed.set(false);
    } catch {
      if (n === this.read) this.failed.set(true);
    }
  }

  protected name(row: { firstName: string; lastName: string }): string {
    return `${row.firstName} ${row.lastName}`;
  }

  protected meta(row: MealSubscriptionRow): string {
    const s = row.subscription!;
    return [
      row.className,
      siteName(this.list()?.rules?.sites ?? [], s.siteId),
      shortNames(this.i18n, s.weekdays),
      perWeek(this.i18n, s.weekdays.length),
      menuName(this.i18n, s.menu),
      periodName(this.i18n, s.period),
    ]
      .filter((part) => part !== '')
      .join(' · ');
  }

  /** The weekdays of a subscription on which its site serves no lunch: "Do". */
  protected days(row: MealSubscriptionRow): string {
    return shortNames(this.i18n, row.subscription!.notServedWeekdays);
  }

  protected async add(): Promise<void> {
    this.picked.set('');
    this.saved.set('');
    this.form.set(false);
    this.adding.set(true);
    try {
      this.students.set(await this.api.students());
    } catch {
      this.failed.set(true);
    }
  }

  /** The student chosen under *Kind anmelden*: the form opens with her. */
  protected choose(id: string): void {
    if (!id) return;
    this.adding.set(false);
    this.picked.set(id);
    this.edit();
  }

  protected reduction(row: MealSubscriptionRow): string {
    const n = row.subscription?.discountHundredths ?? 0;
    return n > 0 ? this.i18n.t('meals.reduction', { percent: percent(n) }) : '';
  }

  protected pick(id: string): void {
    this.saved.set('');
    this.form.set(false);
    this.adding.set(false);
    this.picked.set(id);
  }

  /** The form opens: what was said about the last one goes. */
  protected edit(subscription?: MealSubscription): void {
    this.editing.set(subscription);
    this.saved.set('');
    this.form.set(true);
  }

  /** The form was saved: it closes, and the page says so in its place. */
  protected keep(student: StudentMeals): void {
    this.take(student);
    this.form.set(false);
    this.saved.set(this.i18n.t('meals.form.saved', { name: student.firstName }));
  }

  protected take(student: StudentMeals): void {
    this.changed++;
    this.detail.update((d) => d && { ...d, student });
  }
}
