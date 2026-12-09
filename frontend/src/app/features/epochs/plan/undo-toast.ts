import { ChangeDetectionStrategy, Component, inject, input, output } from '@angular/core';
import { I18n } from '../../../core/i18n/i18n';

/**
 * The toast after a removal (slice 2B.3; UJ-15.S25; boards Browse, Planner, OfferingInfo): "Theater
 * entfernt" with *Rückgängig*. It stays until the student does something else (no timer: business time
 * and waiting are not the page's).
 */
@Component({
  selector: 'sk-undo-toast',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="sk-pl-undo">
      <div class="sk-toast sk-pl-undo-toast" role="status" data-e2e="plan.undo">
        <span data-e2e="plan.undo.text">{{ i18n.t('plan.undo.removed', { title: title() }) }}</span>
        <button
          type="button"
          class="sk-pl-undo-act"
          [disabled]="busy()"
          (click)="undone.emit()"
          data-e2e="plan.undo.act"
        >
          {{ i18n.t('plan.undo.act') }}
        </button>
      </div>
    </div>
  `,
})
export class UndoToast {
  protected readonly i18n = inject(I18n);
  /** The module title with its group. */
  readonly title = input.required<string>();
  readonly busy = input(false);
  readonly undone = output();
}
