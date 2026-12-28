import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import { MealRules } from '../../../gen/schulkern/meals/v1/meals';
import { I18n } from '../../core/i18n/i18n';
import { Icon } from '../../ui/icon';
import { servedText } from './labels';

/** The refusal of a weekday without lunch, with the way forward (UJ-03.E12): the weekdays of the site and *Sekretariat anschreiben*. */
@Component({
  selector: 'sk-not-served',
  imports: [Icon],
  template: `
    <div class="sk-error" role="alert" data-e2e="meals.notServed">
      <sk-icon name="alert" />
      <span>
        {{ text() }}
        @if (rules().officeEmail; as address) {
          <a class="sk-ml-link" [href]="'mailto:' + address" data-e2e="meals.office">{{ i18n.t('meals.office') }}</a>
        }
      </span>
    </div>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class NotServed {
  protected readonly i18n = inject(I18n);
  readonly rules = input.required<MealRules>();
  readonly siteId = input.required<string>();
  protected readonly text = computed(() => servedText(this.i18n, this.rules(), this.siteId()));
}
