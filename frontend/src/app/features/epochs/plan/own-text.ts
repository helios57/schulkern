import { ChangeDetectionStrategy, Component, computed, inject, input, signal } from '@angular/core';
import { I18n } from '../../../core/i18n/i18n';
import { value } from '../../../core/people/labels';
import { Attempt } from '../../../core/rpc/attempt';
import { Icon } from '../../../ui/icon';
import { PlanTexts, textIn, weekKey } from './plan-texts';

/** The longest text, in characters. */
export const MAX_TEXT = 80;

/**
 * The student's own text in a module of her week plan, for example *Aufträge für Geschichte 1* in the study time (issue 426;
 * REQ-CUST-ACAD-086; UJ-02.S104, S105; boards MyWeek, Planner and CoachPlans). Nothing for a module without a text field. She and her coach
 * write it, for every week of the epoch or for the week that is shown; the others read it.
 */
@Component({
  selector: 'sk-own-text',
  imports: [Icon],
  templateUrl: './own-text.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class OwnText {
  protected readonly i18n = inject(I18n);
  protected readonly texts = inject(PlanTexts, { optional: true });

  readonly enrolment = input.required<string>();
  /** The title of the module, for the names of the controls. */
  readonly title = input('');
  /** The page shows one week; the planner shows the epoch, so a text there is for every week. */
  readonly weekly = input(true);

  protected readonly value = value;
  protected readonly max = MAX_TEXT;
  protected readonly field = computed(() => this.texts?.field(this.enrolment()));
  private readonly week = computed(() => (this.weekly() ? (this.texts?.week() ?? '') : ''));
  protected readonly text = computed(() => {
    const field = this.field();
    return field ? textIn(field, this.week()) : '';
  });
  /** The shown week has a text of its own. */
  private readonly hasOwn = computed(
    () => this.week() !== '' && !!this.field()?.weeks.some((w) => weekKey(w.week) === this.week()),
  );
  protected readonly canWrite = computed(() => !!this.field() && !!this.texts?.canWrite());
  protected readonly weekLabel = computed(() => this.texts?.weeks().find((w) => w.key === this.week())?.label ?? '');

  protected readonly editing = signal(false);
  protected readonly draft = signal('');
  /** The text is for the shown week alone. */
  protected readonly single = signal(false);
  protected readonly busy = signal(false);
  protected readonly failed = signal(false);
  private readonly attempt = new Attempt();

  protected open(): void {
    // A week with a text of its own is changed as such.
    this.single.set(this.hasOwn());
    this.draft.set(this.text());
    this.failed.set(false);
    this.editing.set(true);
  }

  protected async save(): Promise<void> {
    if (this.busy() || !this.texts) return;
    const text = this.draft().trim();
    const week = this.single() ? this.week() : '';
    // Without the tick the text holds for the shown week too, also when that one had a text of its own.
    const insteadOf = this.single() || !this.hasOwn() ? '' : this.week();
    this.busy.set(true);
    try {
      const id = this.enrolment();
      await this.texts.save(
        this.attempt.keyFor(id, JSON.stringify([week, insteadOf, text])),
        id,
        text,
        week,
        insteadOf,
      );
      this.attempt.done();
      this.editing.set(false);
      this.failed.set(false);
    } catch (error) {
      console.warn('the text was not saved', error);
      this.failed.set(true);
    } finally {
      this.busy.set(false);
    }
  }
}
