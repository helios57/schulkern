import { ChangeDetectionStrategy, Component, computed, effect, inject, input, signal, untracked } from '@angular/core';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { MyGoal, PlanReflections } from '../../../../gen/schulkern/epochs/v1/completions';
import { I18n, I18nKey } from '../../../core/i18n/i18n';
import type { LocalDate } from '../../../../gen/schulkern/common/v1/types';
import { weekKey, weekRange } from '../plan/plan-notes';
import { PlanNotesApi } from '../plan/plan-notes.api';

const WEEK_QUESTIONS: readonly I18nKey[] = ['plan.nt.q.w.1', 'plan.nt.q.w.2', 'plan.nt.q.w.3'];
const EPOCH_QUESTIONS: readonly I18nKey[] = ['plan.nt.q.e.1', 'plan.nt.q.e.2', 'plan.nt.q.e.3'];

/**
 * *Mein Ziel* and the weekly and epoch reflections of a coachee, read-only, in her plan under *Coachees* (board CoachPlans, slice 2F.4;
 * REQ-CUST-ACAD-024, -037; UJ-15.S32, S35): the goal, "1 von 8 Wochen" with the entries of the weeks and of the epoch. Every teacher
 * and the school admin read them; nobody is told when they change, the screen follows live.
 */
@Component({
  selector: 'sk-plan-notes',
  providers: [PlanNotesApi],
  templateUrl: './plan-notes.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PlanNotes {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(PlanNotesApi);

  readonly studentId = input.required<string>();
  readonly epochId = input.required<string>();

  protected readonly goal = signal<MyGoal | undefined>(undefined);
  protected readonly notes = signal<PlanReflections | undefined>(undefined);
  protected readonly weekQuestions = WEEK_QUESTIONS;
  protected readonly epochQuestions = EPOCH_QUESTIONS;
  protected readonly filled = computed(() => (this.notes()?.weeks ?? []).filter((w) => w.filled));
  protected readonly count = computed(() =>
    this.i18n.t('plan.cn.weeks', { n: this.filled().length, total: this.notes()?.weeks.length ?? 0 }),
  );
  protected readonly epochFilled = computed(() => (this.notes()?.epochAnswers ?? []).some((a) => a !== ''));

  constructor() {
    effect(() => {
      this.api.changes();
      this.studentId();
      this.epochId();
      untracked(() => void this.load());
    });
  }

  protected range(w: { weekStart?: LocalDate; weekEnd?: LocalDate }): string {
    return weekRange(w.weekStart, w.weekEnd);
  }

  protected key(w: { weekStart?: LocalDate }): string {
    return weekKey(w.weekStart);
  }

  private async load(): Promise<void> {
    if (!this.studentId() || !this.epochId()) return;
    try {
      const [goal, notes] = await Promise.all([
        this.api.goal(this.studentId(), this.epochId()),
        this.api.reflections(this.studentId(), this.epochId()),
      ]);
      this.goal.set(goal);
      this.notes.set(notes);
    } catch (e) {
      console.warn('the notes of the coachee did not load', e);
      // Someone who may not read them sees nothing.
      if (e instanceof GrpcError && e.code === GrpcStatus.PERMISSION_DENIED) {
        this.goal.set(undefined);
        this.notes.set(undefined);
      }
    }
  }
}
