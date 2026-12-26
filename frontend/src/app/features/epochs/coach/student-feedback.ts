import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  effect,
  inject,
  input,
  signal,
  untracked,
} from '@angular/core';
import { RouterLink } from '@angular/router';
import { GetStudentFeedbackResponse, YearSummary } from '../../../../gen/schulkern/epochs/v1/evaluation';
import { I18n } from '../../../core/i18n/i18n';
import { value } from '../../../core/people/labels';
import { Button } from '../../../ui/button';
import { EffectLine } from '../../../ui/effect-line';
import { Field, Input } from '../../../ui/field';
import { Icon } from '../../../ui/icon';
import { EvaluationApi } from '../evaluation/evaluation.api';
import { MAX_SUMMARY, summaryBy } from '../evaluation/year-summary';
import { isStale } from '../../../core/drafts/draft-field';
import { Typing } from '../teacher/typing';

/**
 * *Rückmeldungen* of the offerings a student on a feedback level attends in an epoch, read-only (board CoachPlans, slice 2F.12;
 * REQ-CUST-ACAD-051; UJ-16.S53): in the coach's plan of a coachee and in *Epochenplan ansehen* of every teacher. The student and her
 * guardians never read them. Below them the *Jahreszusammenfassungen* of the school year (slice 2F.13; REQ-CUST-ACAD-052; UJ-16.S54),
 * which the coach changes with *Bearbeiten*. Live.
 */
@Component({
  selector: 'sk-student-feedback',
  imports: [Button, EffectLine, Field, Icon, Input, RouterLink],
  providers: [EvaluationApi],
  templateUrl: './student-feedback.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class StudentFeedbackCard {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(EvaluationApi);

  readonly studentId = input.required<string>();
  readonly epochId = input.required<string>();
  readonly epochNumber = input.required<number>();
  readonly firstName = input.required<string>();

  protected readonly data = signal<GetStudentFeedbackResponse | undefined>(undefined);

  protected readonly value = value;
  protected readonly max = MAX_SUMMARY;
  /** The module whose summary is being changed, "" for none, and its text as typed. */
  protected readonly editing = signal('');
  protected readonly draft = signal('');
  private readonly typing = new Typing();
  protected readonly tooLong = computed(() => [...this.draft().trim()].length > MAX_SUMMARY);
  protected readonly saving = signal(false);
  protected readonly failed = signal(false);
  /** Another person saved the text meanwhile: hers stays in the field, the saved one shows below it, and the next *Speichern* replaces it. */
  protected readonly stale = signal(false);
  /** The version the typed text is based on. */
  private version = 0n;

  constructor() {
    effect(() => {
      this.studentId();
      this.epochId();
      untracked(() => {
        this.data.set(undefined);
        this.editing.set('');
      });
    });
    const texts = this.api.follow(
      {
        offering: (id) => this.data()?.offerings.some((o) => o.offeringId === id) ?? true,
        student: (id) => id === this.studentId(),
      },
      inject(DestroyRef),
    );
    effect(() => {
      this.api.changes();
      texts();
      const [student, epoch] = [this.studentId(), this.epochId()];
      untracked(() => void this.load(student, epoch));
    });
  }

  protected by(y: YearSummary): string {
    return summaryBy(this.i18n, y);
  }

  protected type(text: string): void {
    this.draft.set(text);
    this.typing.touch();
  }

  protected edit(y: YearSummary): void {
    this.typing.reset();
    this.draft.set(y.text);
    this.version = y.rowVersion;
    this.failed.set(false);
    this.stale.set(false);
    this.editing.set(y.moduleId);
  }

  protected async save(y: YearSummary): Promise<void> {
    if (this.saving() || this.tooLong()) return;
    this.saving.set(true);
    const mark = this.typing.mark();
    try {
      const saved = await this.api.saveSummary(y, this.draft(), this.version);
      this.data.update((d) =>
        d ? { ...d, summaries: d.summaries.map((s) => (s.moduleId === saved.moduleId ? saved : s)) } : d,
      );
      this.version = saved.rowVersion;
      this.failed.set(false);
      this.stale.set(false);
      // Something typed while the save ran: the field stays open with it.
      if (this.typing.saved(mark)) this.editing.set('');
    } catch (e) {
      console.warn('the year summary did not save', e);
      this.failed.set(true);
      this.stale.set(isStale(e));
      if (isStale(e)) {
        await this.load(this.studentId(), this.epochId());
        this.version = this.data()?.summaries.find((s) => s.moduleId === y.moduleId)?.rowVersion ?? this.version;
      }
    } finally {
      this.saving.set(false);
    }
  }

  private async load(student: string, epoch: string): Promise<void> {
    try {
      const d = await this.api.studentFeedback(student, epoch);
      if (student === this.studentId() && epoch === this.epochId()) this.data.set(d);
    } catch (e) {
      console.warn('the feedback of the student did not load', e);
    }
  }
}
