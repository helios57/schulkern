import { ChangeDetectionStrategy, Component, inject, input } from '@angular/core';
import { I18n } from '../../../core/i18n/i18n';
import { Button } from '../../../ui/button';
import type { SavedText } from '../../../core/drafts/draft-field';

/** A text two people changed: `DraftField` for one that saves as it is typed, a form with a save button brings its own. */
export interface DraftChoice {
  /** What the other person saved; undefined while there is nothing to decide. */
  other(): SavedText | undefined;
  tooLong(): boolean;
  keep(): void;
  take(): void;
}

/**
 * Two people wrote the same text at once (board TeacherModule, slice 2F.12; UJ-16.E60): the typed text is not saved and stays in the field, the
 * saved one shows here, and the person keeps hers or takes the other. Nothing shows while there is nothing to decide.
 */
@Component({
  selector: 'sk-draft-conflict',
  imports: [Button],
  template: `
    @if (field().other(); as o) {
      <div class="sk-vstack sk-vstack--tight" role="alert" data-e2e="draft.conflict">
        <p class="sk-error sk-m0">{{ i18n.t('epochs.draft.stale') }}</p>
        <span class="sk-over">{{ i18n.t('epochs.draft.other') }}</span>
        <p class="sk-sm sk-pre sk-m0" data-e2e="draft.other">{{ o.text || i18n.t('epochs.fb.none') }}</p>
        <div class="sk-actions">
          <button skButton type="button" (click)="field().take()" data-e2e="draft.take">
            {{ i18n.t('epochs.draft.take') }}
          </button>
          <button
            skButton
            variant="primary"
            type="button"
            [disabled]="field().tooLong()"
            (click)="field().keep()"
            data-e2e="draft.keep"
          >
            {{ i18n.t('epochs.draft.keep') }}
          </button>
        </div>
      </div>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class DraftConflict {
  protected readonly i18n = inject(I18n);
  readonly field = input.required<DraftChoice>();
}
