import { ChangeDetectionStrategy, Component, computed, effect, inject, input, signal, untracked } from '@angular/core';
import { YearSummary } from '../../../../gen/schulkern/epochs/v1/evaluation';
import { I18n } from '../../../core/i18n/i18n';
import { value } from '../../../core/people/labels';
import { Field, Input } from '../../../ui/field';
import { DraftField } from '../teacher/draft-field';
import { date } from '../teacher/offering-labels';
import { EvaluationApi } from './evaluation.api';

/** The longest year summary, in characters (REQ-CUST-ACAD-052). */
export const MAX_SUMMARY = 1000;

/**
 * The *Jahreszusammenfassung* of one child in the tab *Rückmeldung* (board TeacherModule, slice 2F.13; REQ-CUST-ACAD-052; UJ-16.S54,
 * E44): the feedback of the year's epochs beside one text that saves as it is typed, from the first day of the year's last epoch to the
 * year's last day; before and after it, and for a teacher of another offering, it is read-only. Live.
 */
@Component({
  selector: 'sk-year-summary',
  imports: [Field, Input],
  templateUrl: './year-summary.html',
  host: { class: 'sk-ys' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class YearSummaryEditor {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(EvaluationApi);

  readonly studentId = input.required<string>();
  readonly offeringId = input.required<string>();
  readonly firstName = input.required<string>();

  protected readonly value = value;
  protected readonly data = signal<YearSummary | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly field = new DraftField(MAX_SUMMARY, async (text) => {
    const d = this.data()!;
    const saved = await this.api.saveSummary(d.studentId, d.moduleId, d.academicYearId, text);
    this.data.set(saved);
    return saved.text;
  });
  protected readonly status = computed(() => {
    const state = this.field.state();
    return this.field.tooLong() || state === 'idle' ? '' : this.i18n.t(`epochs.fb.status.${state}`);
  });
  /** "geändert von Daniel Ryser", or who wrote it. */
  protected readonly by = computed(() => summaryBy(this.i18n, this.data()));
  /** From when to when it can be written, for a reader outside that time. */
  protected readonly time = computed(() => {
    const d = this.data();
    return d?.firstDay && d.lastDay
      ? this.i18n.t('epochs.ys.time', { from: date(d.firstDay, true), to: date(d.lastDay, true) })
      : '';
  });

  constructor() {
    effect(() => {
      this.api.changes();
      const [student, offering] = [this.studentId(), this.offeringId()];
      untracked(() => void this.load(student, offering));
    });
  }

  private async load(student: string, offering: string): Promise<void> {
    try {
      const d = await this.api.summary(student, offering);
      if (student !== this.studentId() || offering !== this.offeringId()) return;
      this.data.set(d);
      this.field.fill(d.text);
      this.failed.set(false);
    } catch (e) {
      console.warn('the year summary did not load', e);
      this.failed.set(true);
    }
  }
}

/** "geschrieben von …" or "geändert von …"; empty while there is no text. */
export function summaryBy(i18n: I18n, d: YearSummary | undefined): string {
  if (!d?.text) return '';
  return d.changed
    ? i18n.t('epochs.ys.changedBy', { name: d.updatedByName })
    : i18n.t('epochs.ys.writtenBy', { name: d.writtenByName });
}
