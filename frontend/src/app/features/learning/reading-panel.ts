import { ChangeDetectionStrategy, Component, computed, inject, input, signal } from '@angular/core';
import { YearReport } from '../../../gen/schulkern/learning/v1/year_report';
import { I18n } from '../../core/i18n/i18n';
import { numericDate, value } from '../../core/people/labels';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';
import type { Held } from './held';
import { Leaving } from './leave';
import { LearningApi } from './learning.api';

/**
 * *Gegenlesen* beside a report (board YearReport; slice 6B.8; REQ-CUST-ACAD-074; UJ-02.S91): the coach hands it on, its reader writes notes and says when
 * she is done, and everyone else reads with whom it is.
 */
@Component({
  selector: 'sk-yr-reading',
  imports: [Button, Icon],
  template: `
    @let x = report().reading!;
    <section class="sk-card sk-vstack" aria-labelledby="yr-t-read" data-e2e="yr.reading">
      <h2 class="sk-h3 sk-m0" id="yr-t-read">
        {{ i18n.t(x.mine ? 'learning.reading.mine' : 'learning.reading.title') }}
      </h2>
      @if (x.mine) {
        <p class="sk-sm sk-m0">{{ i18n.t('learning.reading.mine.help') }}</p>
        <div class="sk-field">
          <label class="sk-label" for="yr-note-s">{{ i18n.t('learning.note.section') }}</label>
          <select class="sk-input" id="yr-note-s" (change)="section.set(value($event))" data-e2e="yr.note.section">
            @for (s of sections(); track s.id) {
              <option [value]="s.id" [selected]="s.id === (section() || sections()[0].id)">{{ s.title }}</option>
            }
          </select>
        </div>
        <div class="sk-field">
          <label class="sk-label" for="yr-note-t">{{ i18n.t('learning.note.text') }}</label>
          <textarea
            class="sk-input sk-yr-area"
            id="yr-note-t"
            rows="3"
            [value]="text()"
            (input)="text.set(value($event))"
            [attr.aria-invalid]="tooLong() ? 'true' : null"
            [attr.aria-describedby]="tooLong() ? 'yr-note-e' : null"
            data-e2e="yr.note.text"
          ></textarea>
          @if (tooLong()) {
            <span class="sk-error" id="yr-note-e" role="alert"
              ><sk-icon name="alert" />{{ i18n.t('learning.note.tooLong') }}</span
            >
          }
        </div>
        <button
          skButton
          class="sk-self-start"
          [disabled]="busy() || tooLong() || text().trim() === ''"
          (click)="note()"
          data-e2e="yr.note.save"
        >
          {{ i18n.t('learning.note.save') }}
        </button>
        <p class="sk-xs sk-muted sk-m0">
          {{ i18n.t('learning.reading.told', { name: report().coachName }) }} {{ count() }}
        </p>
        <button skButton variant="primary" [disabled]="busy()" (click)="close()" data-e2e="yr.reading.done">
          <sk-icon name="check" />{{ i18n.t('learning.reading.done') }}
        </button>
      } @else if (x.withReader) {
        <p class="sk-sm sk-m0" data-e2e="yr.reading.with">
          {{ i18n.t('learning.reading.with', { name: x.readerName }) }}{{ until() }}.
          {{ i18n.t('learning.reading.goesOn') }}
        </p>
      } @else {
        @if (x.readOn) {
          <p class="sk-sm sk-m0" data-e2e="yr.reading.read">
            {{ i18n.t('learning.reading.read', { name: x.readerName, date: date(x.readOn) }) }} {{ count() }}
          </p>
        } @else if (x.readerName) {
          <p class="sk-sm sk-m0" data-e2e="yr.reading.next">
            {{ i18n.t('learning.reading.next', { name: x.readerName }) }}{{ until() }}.
          </p>
        } @else {
          <p class="sk-sm sk-m0" data-e2e="yr.reading.nobody">{{ i18n.t('learning.reading.nobody') }}</p>
        }
        @if (report().canFinish && x.readerName) {
          <p class="sk-xs sk-muted sk-m0">{{ i18n.t('learning.reading.told', { name: x.readerName }) }}</p>
          <button skButton class="sk-self-start" [disabled]="busy()" (click)="give()" data-e2e="yr.reading.give">
            {{ i18n.t(x.readOn ? 'learning.reading.again' : 'learning.reading.give') }}
          </button>
        }
      }
      @if (failed()) {
        <p class="sk-error sk-m0" role="alert" data-e2e="yr.reading.error">
          <sk-icon name="alert" />{{ i18n.t('learning.failed.save') }}
        </p>
      }
    </section>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ReadingPanel {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LearningApi);
  private readonly leaving = inject(Leaving);
  protected readonly value = value;
  protected readonly date = numericDate;

  readonly held = input.required<Held<YearReport>>();
  readonly report = input.required<YearReport>();

  protected readonly section = signal('');
  protected readonly text = signal('');
  protected readonly busy = signal(false);
  protected readonly failed = signal(false);
  protected readonly tooLong = computed(() => [...this.text().trim()].length > 1000);
  protected readonly sections = computed(() =>
    this.report().sections.map((s) => ({
      id: s.sectionId,
      title: s.title || s.fields[0]?.name || this.i18n.t('learning.section.untitled'),
    })),
  );

  protected count(): string {
    const n = this.report().reading!.notes.length;
    return n === 0
      ? ''
      : `${this.i18n.t(n === 1 ? 'learning.reading.count.one' : 'learning.reading.count.other', { n })}.`;
  }

  protected until(): string {
    const due = this.report().reading!.due;
    return due ? `, ${this.i18n.t('learning.stage.day', { date: numericDate(due) })}` : '';
  }

  /** Words that still wait in a field are saved first: whoever reads next sees them. */
  private async run(what: (r: YearReport) => Promise<unknown>, first = false): Promise<boolean> {
    this.busy.set(true);
    this.failed.set(false);
    try {
      if (first && !(await this.leaving.mayLeave())) return false;
      await this.held().act(what);
      return true;
    } catch (error) {
      console.warn('the reading was not saved', error);
      this.failed.set(true);
      return false;
    } finally {
      this.busy.set(false);
    }
  }

  protected give(): Promise<boolean> {
    return this.run((r) => this.api.handOn(r.studentId, r.academicYearId, r.reading?.notes.length ?? 0), true);
  }

  protected close(): Promise<boolean> {
    return this.run((r) => this.api.closeReading(r.studentId, r.academicYearId), true);
  }

  protected async note(): Promise<void> {
    const text = this.text().trim();
    const sectionId = this.section() || this.sections()[0]!.id;
    const saved = await this.run((r) =>
      this.api.saveNote({ studentId: r.studentId, academicYearId: r.academicYearId, noteId: '', sectionId, text }),
    );
    if (saved && this.text().trim() === text) this.text.set('');
  }
}
