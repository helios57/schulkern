import { ChangeDetectionStrategy, Component, computed, inject, input, signal } from '@angular/core';
import { YearReport, YearReportNote } from '../../../gen/schulkern/learning/v1/year_report';
import { I18n } from '../../core/i18n/i18n';
import { checked } from '../../core/people/labels';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';
import { SavedChoice } from '../../ui/saved-choice';
import type { Held } from './held';
import { LearningApi } from './learning.api';

/**
 * The notes of the reader at a section of a report (board YearReport; slice 6B.8; REQ-CUST-ACAD-074; UJ-02.S91): beside the fields, never in the text. The coach
 * ticks them, the reader takes her own out while she has the report. Without a section: the notes whose section is not in the report any more.
 */
@Component({
  selector: 'sk-yr-notes',
  imports: [Button, Icon, SavedChoice],
  template: `
    @for (n of notes(); track n.noteId) {
      <div class="sk-yr-note" data-e2e="yr.note">
        <p class="sk-xs sk-strong sk-m0">
          {{ i18n.t('learning.note.by', { name: n.byName })
          }}{{ !sectionId() && n.sectionTitle ? ' · ' + n.sectionTitle : '' }}
        </p>
        <p class="sk-m0 sk-pre" data-e2e="yr.note.shown">{{ n.text }}</p>
        <label class="sk-check">
          <input
            type="checkbox"
            [skSaved]="n.done"
            #done="skSaved"
            [disabled]="!report().canFinish || !!report().version"
            (change)="done.until(tick($event, n))"
            data-e2e="yr.note.done"
          /><span>{{ i18n.t('learning.note.done') }}</span>
        </label>
        @if (n.mine) {
          <button
            skButton
            variant="ghost"
            class="sk-btn--flush sk-self-start"
            (click)="remove(n)"
            data-e2e="yr.note.remove"
          >
            <sk-icon name="trash" />{{ i18n.t('learning.note.remove') }}
          </button>
        }
      </div>
    }
    @if (failed()) {
      <p class="sk-error sk-m0" role="alert"><sk-icon name="alert" />{{ i18n.t('learning.failed.save') }}</p>
    }
  `,
  host: { class: 'sk-vstack' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SectionNotes {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LearningApi);

  readonly held = input.required<Held<YearReport>>();
  readonly report = input.required<YearReport>();
  readonly sectionId = input('');

  protected readonly failed = signal(false);
  protected readonly notes = computed(() => {
    const { reading, sections } = this.report();
    const here = new Set(sections.map((s) => s.sectionId));
    return (reading?.notes ?? []).filter((n) =>
      this.sectionId() ? n.sectionId === this.sectionId() : !here.has(n.sectionId),
    );
  });

  private async run(what: (r: YearReport) => Promise<unknown>): Promise<boolean> {
    this.failed.set(false);
    try {
      await this.held().act(what);
      return true;
    } catch (error) {
      console.warn('the note was not saved', error);
      this.failed.set(true);
      return false;
    }
  }

  protected tick(event: Event, n: YearReportNote): Promise<unknown> {
    const done = checked(event);
    return this.run((r) => this.api.tickNote(r.studentId, r.academicYearId, n.noteId, done));
  }

  protected remove(n: YearReportNote): Promise<boolean> {
    return this.run((r) =>
      this.api.saveNote({
        studentId: r.studentId,
        academicYearId: r.academicYearId,
        noteId: n.noteId,
        sectionId: '',
        text: '',
      }),
    );
  }
}
