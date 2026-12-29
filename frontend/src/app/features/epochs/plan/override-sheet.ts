import { ChangeDetectionStrategy, Component, inject, input, output, signal } from '@angular/core';
import { I18n } from '../../../core/i18n/i18n';

/** The longest reason (the server refuses more). */
export const REASON_MAX = 500;

/**
 * The sheet of a soft rule for the person who owns it (ADR-23; UJ-15.E2, UJ-17.S45; board Browse): the warning, what the answer
 * will do and the reason, which is required.
 */
@Component({
  selector: 'sk-override-sheet',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="sk-pl-sheet-wrap">
      <section
        class="sk-sheet sk-pl-sheet"
        role="dialog"
        aria-modal="true"
        aria-labelledby="override-sheet-title"
        data-e2e="plan.override.sheet"
      >
        <h2 class="sk-h3" id="override-sheet-title">{{ heading() }}</h2>
        <p class="sk-strong sk-m0">{{ title() }}</p>
        <ul class="sk-pl-warns" data-e2e="plan.override.warnings">
          @for (line of lines(); track line) {
            <li data-e2e="plan.override.warning">{{ line }}</li>
          }
        </ul>
        <p class="sk-sm sk-m0" data-e2e="plan.override.intro">{{ intro() }}</p>
        <div class="sk-field">
          <label class="sk-label" for="override-reason">{{ i18n.t('plan.override.reason') }}</label>
          <textarea
            class="sk-input"
            id="override-reason"
            rows="3"
            [attr.maxlength]="max"
            [attr.aria-invalid]="missing()"
            [value]="reason()"
            (input)="typed($event)"
            data-e2e="plan.override.reason"
          ></textarea>
          @if (missing()) {
            <div class="sk-error" role="alert" data-e2e="plan.override.reason.error">
              {{ i18n.t('plan.override.reason.missing') }}
            </div>
          }
        </div>
        @if (error()) {
          <p class="sk-error sk-m0" role="alert" data-e2e="plan.override.error">{{ i18n.t('plan.override.error') }}</p>
        }
        <div class="sk-actions">
          <button type="button" class="sk-btn" (click)="cancelled.emit()" data-e2e="plan.override.cancel">
            {{ i18n.t('plan.sheet.cancel') }}
          </button>
          <button
            type="button"
            class="sk-btn sk-btn--primary"
            [disabled]="busy()"
            (click)="send()"
            data-e2e="plan.override.confirm"
          >
            {{ confirm() }}
          </button>
        </div>
      </section>
    </div>
  `,
})
export class OverrideSheet {
  protected readonly i18n = inject(I18n);
  protected readonly max = REASON_MAX;
  /** The heading, the offering's title, the warnings, what the answer does and the button. */
  readonly heading = input.required<string>();
  readonly title = input.required<string>();
  readonly lines = input.required<readonly string[]>();
  readonly intro = input.required<string>();
  readonly confirm = input.required<string>();
  readonly busy = input(false);
  /** The call failed: the sheet stays and says so. */
  readonly error = input(false);
  protected readonly reason = signal('');
  protected readonly missing = signal(false);

  readonly confirmed = output<string>();
  readonly cancelled = output();

  protected typed(event: Event): void {
    this.reason.set((event.target as HTMLTextAreaElement).value);
    this.missing.set(false);
  }

  protected send(): void {
    const reason = this.reason().trim();
    if (!reason) {
      this.missing.set(true);
      return;
    }
    this.confirmed.emit(reason);
  }
}
