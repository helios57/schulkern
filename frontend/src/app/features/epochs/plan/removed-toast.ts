import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import { I18n } from '../../../core/i18n/i18n';

/**
 * The toast after a removal or a swap (slice 2B.3; UJ-15.S25; boards Browse, Planner, OfferingInfo): "Theater entfernt". It stays until the
 * student does something else (no timer: business time and waiting are not the page's).
 */
@Component({
  selector: 'sk-removed-toast',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="sk-pl-removed">
      <div class="sk-toast" role="status" data-e2e="plan.removed">{{ text() }}</div>
    </div>
  `,
})
export class RemovedToast {
  private readonly i18n = inject(I18n);
  /** The modules that went. */
  readonly titles = input.required<readonly string[]>();
  protected readonly text = computed(() => this.i18n.t('plan.removed', { title: this.titles().join(', ') }));
}
