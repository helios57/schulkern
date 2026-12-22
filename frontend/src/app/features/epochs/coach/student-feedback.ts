import { ChangeDetectionStrategy, Component, effect, inject, input, signal, untracked } from '@angular/core';
import { GetStudentFeedbackResponse } from '../../../../gen/schulkern/epochs/v1/evaluation';
import { I18n } from '../../../core/i18n/i18n';
import { EvaluationApi } from '../evaluation/evaluation.api';

/**
 * *Rückmeldungen* of the offerings a student on a feedback level attends in an epoch, read-only (board CoachPlans, slice 2F.12;
 * REQ-CUST-ACAD-051; UJ-16.S53): in the coach's plan of a coachee and in *Wochenplan ansehen* of every teacher. The student and her
 * guardians never read them. Live.
 */
@Component({
  selector: 'sk-student-feedback',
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

  constructor() {
    effect(() => {
      this.studentId();
      this.epochId();
      untracked(() => this.data.set(undefined));
    });
    effect(() => {
      this.api.changes();
      const [student, epoch] = [this.studentId(), this.epochId()];
      untracked(() => void this.load(student, epoch));
    });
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
