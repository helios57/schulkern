import { ChangeDetectionStrategy, Component, inject, input } from '@angular/core';
import { YearReportNote } from '../../../gen/schulkern/learning/v1/year_report';
import { I18n } from '../../core/i18n/i18n';
import { Icon } from '../../ui/icon';

/** The notes of the second reading beside a finished report (board YearReport, *Fertig*; slice 9B.51; REQ-CUST-ACAD-074; UJ-02.S123): the coach and the school leadership read them; nobody changes them any more. */
@Component({
  selector: 'sk-yr-reading-notes',
  imports: [Icon],
  template: `
    <h2 class="sk-h3 sk-m0" id="yr-t-notes">{{ i18n.t('learning.reading.notes') }}</h2>
    <p class="sk-xs sk-muted sk-m0">{{ i18n.t('learning.reading.notes.help') }}</p>
    @for (n of notes(); track n.noteId) {
      <div class="sk-yr-note" data-e2e="yr.finished.note">
        <p class="sk-xs sk-strong sk-m0">
          {{ i18n.t('learning.note.by', { name: n.byName }) }}{{ n.sectionTitle ? ' · ' + n.sectionTitle : '' }}
        </p>
        <p class="sk-m0 sk-pre">{{ n.text }}</p>
        @if (n.done) {
          <p class="sk-xs sk-muted sk-m0"><sk-icon name="check" /> {{ i18n.t('learning.note.done') }}</p>
        }
      </div>
    }
  `,
  host: { class: 'sk-card sk-vstack', role: 'region', 'aria-labelledby': 'yr-t-notes' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ReadingNotes {
  protected readonly i18n = inject(I18n);
  readonly notes = input.required<readonly YearReportNote[]>();
}
