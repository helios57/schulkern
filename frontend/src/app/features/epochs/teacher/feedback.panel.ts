import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  output,
  signal,
  untracked,
} from '@angular/core';
import { FeedbackRow, LevelEvaluationMode, OfferingFeedback } from '../../../../gen/schulkern/epochs/v1/evaluation';
import { PeopleSearch } from '../../../core/lists/people-search';
import { ListSearch } from '../../../core/lists/search';
import { I18n } from '../../../core/i18n/i18n';
import { value } from '../../../core/people/labels';
import { Button } from '../../../ui/button';
import { Chip } from '../../../ui/chip';
import { EffectLine } from '../../../ui/effect-line';
import { Field, Input } from '../../../ui/field';
import { EvaluationApi } from '../evaluation/evaluation.api';
import { YearSummaryEditor } from '../evaluation/year-summary';
import { DraftConflict } from './draft-conflict';
import { DraftField, SavedText } from '../../../core/drafts/draft-field';

/** The limits of the two parts, in characters (REQ-CUST-ACAD-051). */
const MAX_GENERAL = 1000;
const MAX_PERSONAL = 400;

/**
 * *Rückmeldung* of an offering (board TeacherModule, slice 2F.12; REQ-CUST-ACAD-051; UJ-16.S53, E43): one general part for every child
 * and one or two sentences per participant on a feedback level. Each text saves as it is typed; a teacher of another offering reads.
 * The page loads the feedback and passes it in; it follows live.
 */
@Component({
  selector: 'sk-feedback-panel',
  imports: [Button, Chip, DraftConflict, EffectLine, Field, Input, PeopleSearch, YearSummaryEditor],
  templateUrl: './feedback.panel.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class FeedbackPanel {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(EvaluationApi);

  readonly feedback = input.required<OfferingFeedback>();
  readonly saved = output<OfferingFeedback>();

  protected readonly value = value;
  /** A child whose level prints the year summary in the *Jahresbericht* offers it (slice 2F.13). */
  protected readonly yearReport = LevelEvaluationMode.LEVEL_EVALUATION_MODE_FEEDBACK_YEAR_REPORT;
  /** The child whose *Jahreszusammenfassung* is open; empty for none. */
  protected readonly opened = signal('');
  protected readonly general = new DraftField(
    MAX_GENERAL,
    async (text, version) =>
      generalOf(this.show(await this.api.saveFeedback(this.feedback().offeringId, { text, version }, []))),
    async () => generalOf(await this.read()),
  );
  private readonly fields = new Map<string, DraftField>();
  protected readonly rows = computed(() => this.feedback().rows.map((row) => ({ row, field: this.fieldOf(row) })));
  protected readonly search = new ListSearch();
  protected readonly found = computed(() => this.search.find(this.rows(), (r) => [r.row.name, r.row.className]));
  /** Whom the search finds, and every row whose sentences are not saved or whose year summary is open: a search never takes away what is typed. */
  protected readonly shown = computed(() => {
    const found = new Set(this.found());
    return this.rows().filter(
      (r) => found.has(r) || r.row.studentId === this.opened() || r.field.changed() || !!r.field.other(),
    );
  });

  constructor() {
    effect(() => {
      this.api.connects();
      untracked(() => [this.general, ...this.fields.values()].forEach((f) => f.resume()));
    });
    effect(() => {
      const f = this.feedback();
      untracked(() => {
        this.general.fill(generalOf(f));
        for (const r of f.rows) this.fieldOf(r).fill(sentencesOf(f, r.studentId));
      });
    });
  }

  private fieldOf(row: FeedbackRow): DraftField {
    let field = this.fields.get(row.studentId);
    if (!field) {
      const studentId = row.studentId;
      field = new DraftField(
        MAX_PERSONAL,
        async (text, rowVersion) =>
          sentencesOf(
            this.show(
              await this.api.saveFeedback(this.feedback().offeringId, undefined, [{ studentId, text, rowVersion }]),
            ),
            studentId,
          ),
        async () => sentencesOf(await this.read(), studentId),
      );
      this.fields.set(row.studentId, field);
    }
    return field;
  }

  private read(): Promise<OfferingFeedback> {
    return this.api.feedback(this.feedback().offeringId).then((f) => this.show(f));
  }

  private show(f: OfferingFeedback): OfferingFeedback {
    this.saved.emit(f);
    return f;
  }

  protected toggle(studentId: string): void {
    this.opened.set(this.opened() === studentId ? '' : studentId);
  }

  protected status(field: DraftField): string {
    const state = field.state();
    return field.tooLong() || field.other() || state === 'idle' ? '' : this.i18n.t(`epochs.fb.status.${state}`);
  }
}

function generalOf(f: OfferingFeedback): SavedText {
  return { text: f.generalText, version: f.generalVersion };
}

function sentencesOf(f: OfferingFeedback, studentId: string): SavedText {
  const row = f.rows.find((r) => r.studentId === studentId);
  return { text: row?.text ?? '', version: row?.rowVersion ?? 0n };
}
