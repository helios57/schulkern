import { ChangeDetectionStrategy, Component, computed, effect, inject, input, signal, untracked } from '@angular/core';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { MyGoal, PlanReflections } from '../../../../gen/schulkern/epochs/v1/completions';
import { I18n } from '../../../core/i18n/i18n';
import { cardTexts } from '../../../core/lazy-card';
import type { LocalDate } from '../../../../gen/schulkern/common/v1/types';
import { weekKey, weekRange } from '../plan/plan-notes';
import { PlanNotesApi } from '../plan/plan-notes.api';
import { catalogOf } from '../plan/reflection-entry';
import { ReflectionEpochEntry } from '../plan/reflection-epoch';
import { ReflectionWeekEntry } from '../plan/reflection-week';
import { reflectionDictionary } from '../plan/reflection.i18n';

/**
 * *Mein Ziel* and the weekly and epoch reflections of a coachee, read-only, in her plan under *Coachees* (board CoachPlans, slices 2F.4 and
 * 2F.11; REQ-CUST-ACAD-024, -037; UJ-15.S32, S35, S47): the goal, "1 von 8 Wochen" with the entries of the weeks and of the epoch. Every teacher
 * and the school admin read them; nobody is told when they change, the screen follows live.
 */
@Component({
  selector: 'sk-plan-notes',
  imports: [ReflectionEpochEntry, ReflectionWeekEntry],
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
  /** Counts the reads: only the answer of the newest one is shown, whichever comes in last. */
  private reads = 0;
  protected readonly filled = computed(() => (this.notes()?.weeks ?? []).filter((w) => w.filled));
  protected readonly count = computed(() =>
    this.i18n.t('plan.cn.weeks', { n: this.filled().length, total: this.notes()?.weeks.length ?? 0 }),
  );
  protected readonly epochFilled = computed(() => this.epochTexts().some((a) => a !== ''));

  constructor() {
    cardTexts(['reflection', reflectionDictionary]);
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

  protected catalog(id: string) {
    return catalogOf(this.notes(), id);
  }

  /** The answers of the epoch, those to the earlier questions included. */
  private epochTexts(): readonly string[] {
    const n = this.notes();
    return n ? [...n.epochTexts, ...n.epochAnswers] : [];
  }

  protected key(w: { weekStart?: LocalDate }): string {
    return weekKey(w.weekStart);
  }

  private async load(): Promise<void> {
    if (!this.studentId() || !this.epochId()) return;
    const read = ++this.reads;
    try {
      const [goal, notes] = await Promise.all([
        this.api.goal(this.studentId(), this.epochId()),
        this.api.reflections(this.studentId(), this.epochId()),
      ]);
      if (read !== this.reads) return;
      this.goal.set(goal);
      this.notes.set(notes);
    } catch (e) {
      if (read !== this.reads) return;
      console.warn('the notes of the coachee did not load', e);
      // Someone who may not read them sees nothing.
      if (e instanceof GrpcError && e.code === GrpcStatus.PERMISSION_DENIED) {
        this.goal.set(undefined);
        this.notes.set(undefined);
      }
    }
  }
}
