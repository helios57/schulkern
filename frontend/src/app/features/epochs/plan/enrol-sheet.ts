import { ChangeDetectionStrategy, Component, computed, inject, input, output, signal } from '@angular/core';
import { I18n } from '../../../core/i18n/i18n';

/** The longest note (the server refuses more). */
export const NOTE_MAX = 500;

/**
 * *Trotzdem einschreiben* (slice 2B.4; UJ-14.S5, UJ-15.E14; boards Browse, OfferingInfo, Planner): the
 * warnings of a pick and an optional note for the one who decides. Nothing blocks: the enrolment is
 * saved and waits.
 */
@Component({
  selector: 'sk-enrol-sheet',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <div class="sk-pl-sheet-wrap">
      <section
        class="sk-sheet sk-pl-sheet"
        role="dialog"
        aria-modal="true"
        aria-labelledby="enrol-sheet-title"
        data-e2e="plan.sheet"
      >
        <h2 class="sk-h3" id="enrol-sheet-title">
          {{ i18n.t(swap() ? 'plan.search.act.enrol' : 'plan.sheet.title') }}
        </h2>
        <p class="sk-strong sk-m0">{{ title() }}</p>
        @if (lines().length > 0) {
          <ul class="sk-pl-warns" data-e2e="plan.sheet.warnings">
            @for (line of lines(); track line) {
              <li data-e2e="plan.sheet.warning">{{ line }}</li>
            }
          </ul>
        }
        @if (series()) {
          <p class="sk-sm sk-m0" data-e2e="plan.sheet.series">{{ i18n.t('plan.sheet.series') }}</p>
        }
        @if (goes()) {
          <p class="sk-sm sk-m0" data-e2e="plan.sheet.goes">{{ goes() }}</p>
        }
        @if (!swap()) {
          <p class="sk-sm sk-m0" data-e2e="plan.sheet.intro">
            {{ intro() || i18n.t('plan.sheet.intro') }}
          </p>
          <div class="sk-field">
            <label class="sk-label" for="enrol-note">{{ i18n.t('plan.sheet.note') }}</label>
            <textarea
              class="sk-input"
              id="enrol-note"
              rows="3"
              [attr.maxlength]="max"
              [value]="note()"
              (input)="typed($event)"
              data-e2e="plan.sheet.note"
            ></textarea>
            <div class="sk-help">{{ i18n.t('plan.sheet.note.help') }}</div>
          </div>
        }
        <div class="sk-actions">
          <button type="button" class="sk-btn" (click)="cancelled.emit()" data-e2e="plan.sheet.cancel">
            {{ i18n.t('plan.sheet.cancel') }}
          </button>
          <button
            type="button"
            class="sk-btn sk-btn--primary"
            [disabled]="busy()"
            (click)="confirmed.emit(note().trim())"
            data-e2e="plan.sheet.confirm"
          >
            {{ i18n.t(swap() ? 'plan.search.act.enrol' : 'plan.sheet.confirm') }}
          </button>
        </div>
      </section>
    </div>
  `,
})
export class EnrolSheet {
  protected readonly i18n = inject(I18n);
  protected readonly max = NOTE_MAX;
  /** The module title with its group. */
  readonly title = input.required<string>();
  readonly lines = input.required<readonly string[]>();
  readonly busy = input(false);
  /** "Wird dafür entfernt: …": the choices the pick takes out of the plan (REQ-CUST-ACAD-008). */
  readonly goes = input('');
  /** A module for the whole year is involved: nothing is replaced, and the sheet says why. */
  readonly series = input(false);
  /** Nothing warns: the sheet only names what goes, and the pick counts at once. */
  protected readonly swap = computed(() => this.lines().length === 0 && this.goes() !== '');
  /** Staff enrol on the student's behalf (slice 2C.3): what happens with the entry, instead of the student's text. */
  readonly intro = input('');
  protected readonly note = signal('');
  protected typed(event: Event): void {
    this.note.set((event.target as HTMLTextAreaElement).value);
  }
  readonly confirmed = output<string>();
  readonly cancelled = output();
}
