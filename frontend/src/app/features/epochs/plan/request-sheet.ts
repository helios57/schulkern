import { ChangeDetectionStrategy, Component, inject, input, output, signal } from '@angular/core';
import { I18n } from '../../../core/i18n/i18n';

/** The longest reason (the server refuses more). */
export const REASON_MAX = 500;

/**
 * The sheet of a soft rule the person may not override herself (slice 2D.4; ADR-23; UJ-15.E2, UJ-16.S24; boards Browse and
 * Planner): the warning, what the answer will do and a reason, then *Anfrage senden* to the owner of the rule. A removal
 * after the window needs no reason from the student; a place over the maximum does, and so does the coach's own removal.
 */
@Component({
  selector: 'sk-request-sheet',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="sk-pl-sheet-wrap">
      <section
        class="sk-sheet sk-pl-sheet"
        role="dialog"
        aria-modal="true"
        aria-labelledby="request-sheet-title"
        data-e2e="plan.request.sheet"
      >
        <h2 class="sk-h3" id="request-sheet-title">{{ heading() }}</h2>
        <p class="sk-strong sk-m0">{{ title() }}</p>
        <ul class="sk-pl-warns" data-e2e="plan.request.warnings">
          @for (line of lines(); track line) {
            <li data-e2e="plan.request.warning">{{ line }}</li>
          }
        </ul>
        <p class="sk-sm sk-m0" data-e2e="plan.request.intro">{{ intro() }}</p>
        <div class="sk-field">
          <label class="sk-label" for="request-reason">{{ reasonLabel() }}</label>
          <textarea
            class="sk-input"
            id="request-reason"
            rows="3"
            [attr.maxlength]="max"
            [attr.aria-invalid]="missing()"
            [value]="reason()"
            (input)="typed($event)"
            data-e2e="plan.request.reason"
          ></textarea>
          @if (missing()) {
            <div class="sk-error" role="alert" data-e2e="plan.request.reason.error">
              {{ i18n.t('plan.request.reason.missing') }}
            </div>
          }
        </div>
        @if (error()) {
          <p class="sk-error sk-m0" role="alert" data-e2e="plan.request.error">{{ i18n.t('plan.request.error') }}</p>
        }
        <div class="sk-actions">
          <button type="button" class="sk-btn" (click)="cancelled.emit()" data-e2e="plan.request.cancel">
            {{ i18n.t('plan.sheet.cancel') }}
          </button>
          <button
            type="button"
            class="sk-btn sk-btn--primary"
            [disabled]="busy()"
            (click)="send()"
            data-e2e="plan.request.confirm"
          >
            {{ confirm() }}
          </button>
        </div>
      </section>
    </div>
  `,
})
export class RequestSheet {
  protected readonly i18n = inject(I18n);
  protected readonly max = REASON_MAX;
  /** The heading, the offering's title, the warnings, what the answer does, the reason's label and the button. */
  readonly heading = input.required<string>();
  readonly title = input.required<string>();
  readonly lines = input.required<readonly string[]>();
  readonly intro = input.required<string>();
  readonly reasonLabel = input.required<string>();
  readonly confirm = input.required<string>();
  /** The reason is required (a place over the maximum, the coach's own removal). */
  readonly required = input(false);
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
    if (this.required() && !reason) {
      this.missing.set(true);
      return;
    }
    this.confirmed.emit(reason);
  }
}
