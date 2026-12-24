import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { GetFamilyMealsResponse, MealSubscription, StudentMeals } from '../../../gen/schulkern/meals/v1/meals';
import { I18n } from '../../core/i18n/i18n';
import { SessionStore } from '../../core/rpc/session.store';
import { SaveNote } from '../../core/settings/save-note';
import { DailyTabs } from '../../core/shell/daily-tabs';
import { Button } from '../../ui/button';
import { MealForm } from './meal-form';
import { MealsApi } from './meals.api';
import { MealsTabs, inDaily } from './meals-tabs';
import { StudentMealsView } from './student-meals';

/** *Mittagstisch* of a guardian (board MealSubscription, states *Eltern*; UJ-03.S11): her children, one at a time. */
@Component({
  selector: 'sk-family-meals-page',
  imports: [Button, DailyTabs, MealForm, MealsTabs, SaveNote, StudentMealsView],
  templateUrl: './family.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class FamilyMealsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(MealsApi);
  /** The lunch is one of several pages of *Alltag*: their tabs come first, then the two of the lunch. */
  protected readonly daily = inDaily(inject(SessionStore));

  protected readonly data = signal<GetFamilyMealsResponse | undefined>(undefined);
  protected readonly failed = signal(false);
  private readonly picked = signal('');
  protected readonly form = signal(false);
  /** The subscription the form changes; none to subscribe. */
  protected readonly editing = signal<MealSubscription | undefined>(undefined);
  protected readonly saved = signal('');

  protected readonly children = computed(() => this.data()?.children ?? []);
  protected readonly child = computed(
    () => this.children().find((c) => c.studentId === this.picked()) ?? this.children()[0],
  );

  /** The child shown, as a list of one: another child gets a view of her own. */
  protected readonly shown = computed(() => this.children().filter((c) => c === this.child()));

  constructor() {
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
  }

  /** The newest read, and how many changes were answered: an answer from before one of them is older than the page. */
  private asked = 0;
  private changed = 0;

  private async load(): Promise<void> {
    const [n, seen] = [++this.asked, this.changed];
    try {
      const data = await this.api.family();
      if (n !== this.asked) return;
      if (seen !== this.changed) return this.load();
      this.data.set(data);
      this.failed.set(false);
    } catch {
      if (n === this.asked) this.failed.set(true);
    }
  }

  protected pick(id: string): void {
    this.picked.set(id);
    this.form.set(false);
    this.saved.set('');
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

  /** Takes the child as the server answered it after a change. */
  protected take(student: StudentMeals): void {
    this.changed++;
    this.data.update(
      (d) => d && { ...d, children: d.children.map((c) => (c.studentId === student.studentId ? student : c)) },
    );
  }
}
