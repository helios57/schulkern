import { ChangeDetectionStrategy, Component, inject } from '@angular/core';
import { I18n } from '../../../core/i18n/i18n';
import { value } from '../../../core/people/labels';
import { PlanTexts } from './plan-texts';

/**
 * The week a plan is shown for (issue #426; REQ-CUST-ACAD-086; UJ-02.S105; boards MyWeek and CoachPlans): only where the plan has a text of the
 * student, the one thing in it that can differ from week to week.
 */
@Component({
  selector: 'sk-text-week',
  template: `
    @if (texts.week()) {
      <label class="sk-ot-week"
        ><span class="sk-label">{{ i18n.t('plan.text.week') }}</span>
        <select class="sk-input" (change)="texts.choose(value($event))" data-e2e="ownText.week">
          @for (w of texts.weeks(); track w.key) {
            <option [value]="w.key" [selected]="w.key === texts.week()">{{ w.label }}</option>
          }
        </select></label
      >
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class TextWeek {
  protected readonly i18n = inject(I18n);
  protected readonly texts = inject(PlanTexts);
  protected readonly value = value;
}
