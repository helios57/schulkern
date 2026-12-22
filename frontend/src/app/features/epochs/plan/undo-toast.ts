import { ChangeDetectionStrategy, Component, computed, inject, input, output } from '@angular/core';
import { I18n } from '../../../core/i18n/i18n';
import { Undo } from './plan';

/**
 * The toast after a removal or a swap (slice 2B.3; UJ-15.S25; boards Browse, Planner, OfferingInfo): "Theater
 * entfernt" with *Rückgängig*. It stays until the student does something else (no timer: business time
 * and waiting are not the page's).
 */
@Component({
  selector: 'sk-undo-toast',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="sk-pl-undo">
      <div class="sk-toast sk-pl-undo-toast" role="status" data-e2e="plan.undo">
        <span data-e2e="plan.undo.text">{{ text() }}</span>
        @if (!undo().lost) {
          <button
            type="button"
            class="sk-pl-undo-act"
            [disabled]="busy()"
            (click)="undone.emit()"
            data-e2e="plan.undo.act"
          >
            {{ i18n.t('plan.undo.act') }}
          </button>
        }
      </div>
    </div>
  `,
})
export class UndoToast {
  protected readonly i18n = inject(I18n);
  /** What went, or what an undo could not bring back. */
  readonly undo = input.required<Undo>();
  protected readonly text = computed(() => {
    const { enrolments, lost } = this.undo();
    return lost
      ? this.i18n.t('plan.undo.lost', { titles: lost.join(', ') })
      : this.i18n.t('plan.undo.removed', { title: enrolments.map((e) => e.title).join(', ') });
  });
  readonly busy = input(false);
  readonly undone = output();
}
