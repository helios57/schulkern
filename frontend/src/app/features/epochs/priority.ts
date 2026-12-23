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
import { Offering, PlacePriority, PriorityRule } from '../../../gen/schulkern/epochs/v1/offerings';
import { I18n, I18nKey } from '../../core/i18n/i18n';
import { GRADES, gradeNames, gradePick, value } from '../../core/people/labels';

/** Which grades get the places of a limited offering first (*Vortritt*, wish 441; REQ-CUST-ACAD-090; UJ-02.S116, S117). */

/** "Vortritt: 11H"; "" when nobody has priority. */
export function priorityText(i18n: I18n, grades: readonly number[]): string {
  return grades.length > 0 ? i18n.t('plan.priority.line', { grades: gradeNames(i18n, grades).join(', ') }) : '';
}

/** Whether a rule can be saved: chosen grades need at least one. */
export const complete = (p: PlacePriority): boolean =>
  p.rule !== PriorityRule.PRIORITY_RULE_GRADES || p.grades.length > 0;

export const offeringPriority = (i18n: I18n, o: Offering | null | undefined): string =>
  priorityText(i18n, o?.priorityGrades ?? []);

const NAMES: Readonly<Partial<Record<PriorityRule, I18nKey>>> = {
  [PriorityRule.PRIORITY_RULE_NONE]: 'plan.priority.none',
  [PriorityRule.PRIORITY_RULE_LAST_OF_LEVEL]: 'plan.priority.last',
  [PriorityRule.PRIORITY_RULE_GRADES]: 'plan.priority.grades',
};

/**
 * The choice of a rule and, for *Klassenstufen wählen*, of its grades: in the form of an offering (with the default of the school as the
 * first choice) and in the settings. *Klassenstufen wählen* without a grade is told to the page too, which does not save it (`complete`).
 */
@Component({
  selector: 'sk-priority-choice',
  template: `
    <select
      class="sk-input"
      [id]="fieldId()"
      [disabled]="disabled()"
      (change)="pick(+value($event))"
      data-e2e="priority.rule"
    >
      @for (r of rules(); track r) {
        <option [value]="r" [selected]="r === rule()">{{ name(r) }}</option>
      }
    </select>
    @if (rule() === byGrades) {
      <fieldset class="sk-pr-grades" data-e2e="priority.grades">
        <legend class="sk-vh">{{ i18n.t('plan.priority.grades') }}</legend>
        @for (g of all; track g) {
          <label class="sk-check"
            ><input
              type="checkbox"
              [checked]="grades().includes(g)"
              [disabled]="disabled()"
              (change)="toggle(g)"
              [attr.data-e2e]="'priority.grade.' + g"
            />{{ gradePick(i18n, g) }}</label
          >
        }
      </fieldset>
      @if (grades().length === 0) {
        <div class="sk-error" role="alert" data-e2e="priority.missing">{{ i18n.t('plan.priority.missing') }}</div>
      }
    }
  `,
  host: { class: 'sk-vstack sk-vstack--tight' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PriorityChoice {
  protected readonly i18n = inject(I18n);
  readonly fieldId = input.required<string>();
  readonly priority = input.required<PlacePriority | undefined>();
  readonly rules = input.required<readonly PriorityRule[]>();
  /** What the default of the school gives here, for the choice *Wie in den Einstellungen*. */
  readonly school = input<readonly number[]>([]);
  readonly disabled = input(false);
  readonly picked = output<PlacePriority>();

  protected readonly value = value;
  protected readonly gradePick = gradePick;
  protected readonly all = GRADES;
  protected readonly byGrades = PriorityRule.PRIORITY_RULE_GRADES;
  protected readonly rule = signal(PriorityRule.PRIORITY_RULE_NONE);
  protected readonly grades = signal<readonly number[]>([]);
  /** The rule as it came last. */
  private known = '';
  private readonly schoolText = computed(() =>
    this.school().length > 0 ? gradeNames(this.i18n, this.school()).join(', ') : this.i18n.t('plan.priority.nobody'),
  );

  constructor() {
    effect(() => {
      const p = this.priority();
      untracked(() => {
        if (!p) return;
        // *Klassenstufen wählen* without a grade yet is not saved: the same rule read again does not take the choice back.
        const same = JSON.stringify(p) === this.known;
        this.known = JSON.stringify(p);
        if (same && this.rule() === this.byGrades && this.grades().length === 0) return;
        this.rule.set(p.rule);
        this.grades.set(p.grades);
      });
    });
  }

  protected name(rule: PriorityRule): string {
    return rule === PriorityRule.PRIORITY_RULE_SCHOOL
      ? this.i18n.t('plan.priority.school', { grades: this.schoolText() })
      : this.i18n.t(NAMES[rule]!);
  }

  protected pick(rule: PriorityRule): void {
    this.rule.set(rule);
    this.grades.set([]);
    this.picked.emit({ rule, grades: [] });
  }

  protected toggle(grade: number): void {
    const has = this.grades().includes(grade);
    this.grades.update((list) => (has ? list.filter((g) => g !== grade) : [...list, grade].sort((a, b) => a - b)));
    this.picked.emit({ rule: this.byGrades, grades: [...this.grades()] });
  }
}
