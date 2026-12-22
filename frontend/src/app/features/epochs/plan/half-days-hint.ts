import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import type { OutsideHalfDay } from '../../../../gen/schulkern/epochs/v1/plans';
import { I18n, I18nKey } from '../../../core/i18n/i18n';
import { Icon } from '../../../ui/icon';

const DAYS: readonly I18nKey[] = [
  'plan.dayShort.1',
  'plan.dayShort.2',
  'plan.dayShort.3',
  'plan.dayShort.4',
  'plan.dayShort.5',
];

/**
 * Something of the plan lies in a half-day the child does not attend (boards CoachPlans, Planner; slice 5B.3; UJ-02.E19;
 * REQ-CUST-ACAD-008): a hint that stops nothing. Without half-days in the installation there is none.
 */
@Component({
  selector: 'sk-half-days-hint',
  imports: [Icon],
  template: `
    @if (lines().length > 0) {
      <div class="sk-banner" role="status" data-e2e="plan.halfDays">
        <sk-icon name="alert" />
        <div class="sk-grow sk-min0">
          @for (l of lines(); track l.title) {
            <p class="sk-m0">
              <span class="sk-strong" data-e2e="plan.halfDays.title">{{ l.title }}</span> {{ l.blocks }}
            </p>
          }
          {{ i18n.t(staff() ? 'plan.halfDays.staff' : 'plan.halfDays.family', { name: name() }) }}
        </div>
      </div>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class HalfDaysHint {
  protected readonly i18n = inject(I18n);
  readonly outside = input.required<readonly OutsideHalfDay[]>();
  /** The child's first name. */
  readonly name = input.required<string>();
  /** The coach or the office reads it, not the family. */
  readonly staff = input(false);
  protected readonly lines = computed(() =>
    this.outside().map((o) => ({
      title: this.i18n.t(o.afternoon ? 'plan.halfDays.afternoon' : 'plan.halfDays.morning', {
        day: this.i18n.t(DAYS[o.weekday - 1] ?? DAYS[0]!),
        name: this.name(),
      }),
      blocks: `${o.blocks.join(', ')}.`,
    })),
  );
}
