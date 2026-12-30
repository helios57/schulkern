import { ChangeDetectionStrategy, Component, computed, inject, input, signal } from '@angular/core';
import { YearReport, YearReportNote } from '../../../gen/schulkern/learning/v1/year_report';
import { I18n } from '../../core/i18n/i18n';
import { checked } from '../../core/people/labels';
import { LastChoice } from '../../core/rpc/last-choice';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';
import { SavedChoice } from '../../ui/saved-choice';
import type { Held } from './held';
import { LearningApi } from './learning.api';

/**
 * The notes of the reader in the box of the second reading (slice 6B.8; REQ-CUST-ACAD-074; UJ-02.S91): each with its section, never in the text. The coach
 * ticks them, the reader takes her own out while she has the report.
 */
@Component({
  selector: 'sk-yr-notes',
  imports: [Button, Icon, SavedChoice],
  template: `
    @for (n of notes(); track n.noteId) {
      <div class="sk-yr-note" data-e2e="yr.note">
        <p class="sk-xs sk-strong sk-m0">{{ i18n.t('learning.note.by', { name: n.byName }) }}{{ section(n) }}</p>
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

  protected readonly failed = signal(false);
  protected readonly notes = computed(() => this.report().reading?.notes ?? []);

  private readonly choices = new LastChoice();

  /** " · Lernen": the section of a note, or the first field of one without a title. */
  protected section(n: YearReportNote): string {
    const at = this.report().sections.find((s) => s.sectionId === n.sectionId);
    const title = n.sectionTitle || at?.fields[0]?.name;
    return title ? ` · ${title}` : '';
  }

  /** Does something with a note; of several quick choices of one control only the last one says that it was refused. */
  private run(control: string, what: (r: YearReport) => Promise<unknown>): Promise<boolean> {
    this.failed.set(false);
    return this.choices.save(
      control,
      () => this.held().act(what),
      () => this.failed.set(true),
    );
  }

  protected tick(event: Event, n: YearReportNote): Promise<unknown> {
    const done = checked(event);
    return this.run(`tick ${n.noteId}`, (r) => this.api.tickNote(r.studentId, r.academicYearId, n.noteId, done));
  }

  protected remove(n: YearReportNote): Promise<boolean> {
    return this.run(`remove ${n.noteId}`, (r) =>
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
