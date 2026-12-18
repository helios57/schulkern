import { ChangeDetectionStrategy, Component, computed, inject, input, output, signal } from '@angular/core';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { CompletionRow } from '../../../../gen/schulkern/epochs/v1/completions';
import { I18n } from '../../../core/i18n/i18n';
import { EffectLine } from '../../../ui/effect-line';
import { Field, Input } from '../../../ui/field';
import { Icon } from '../../../ui/icon';
import { CompletionApi } from './completion.api';
import { GoalsProblem, goalsProblem } from './completion';

/**
 * The editor of the individual learning goals of one participant (board TeacherModule, slice 2F.5; REQ-CUST-ACAD-031; UJ-16.S28, E16,
 * E18): it starts with the goals the sheet shows (the module's, or her own), which can be reworded, removed and added to. Nothing is
 * saved while a line is too long or there are more than 15; what is typed stays. *Auf Modulziele zurücksetzen* takes her own goals
 * back. Saving tells the student, her guardians and her coach (never the person who saves).
 */
@Component({
  selector: 'sk-goals-editor',
  imports: [EffectLine, Field, Icon, Input],
  templateUrl: './goals-editor.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class GoalsEditor {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(CompletionApi);

  readonly row = input.required<CompletionRow>();
  /** The editor is closed without a change, or after one. */
  readonly closed = output<void>();
  /** The participant's row as the server saved it. */
  readonly saved = output<CompletionRow>();

  protected readonly typed = signal<string[] | undefined>(undefined);
  protected readonly problem = signal<GoalsProblem | undefined>(undefined);
  protected readonly failed = signal(false);
  protected readonly saving = signal(false);
  /** The lines: what is typed, else the goals of the sheet. */
  protected readonly lines = computed(() => this.typed() ?? this.row().goals.map((g) => g.text));
  protected readonly countError = computed(() => this.problem()?.code === 'count');

  protected lineError(i: number): string {
    const p = this.problem();
    return p?.code === 'length' && p.line === i ? this.i18n.t('epochs.ge.error.length') : '';
  }

  protected type(i: number, ev: Event): void {
    this.typed.set(this.lines().map((l, j) => (j === i ? (ev.target as HTMLInputElement).value : l)));
    this.problem.set(undefined);
  }

  protected add(): void {
    this.typed.set([...this.lines(), '']);
    this.problem.set(undefined);
  }

  protected remove(i: number): void {
    this.typed.set(this.lines().filter((_, j) => j !== i));
    this.problem.set(undefined);
  }

  protected async save(): Promise<void> {
    const found = goalsProblem(this.lines());
    this.problem.set(found);
    if (found) return;
    await this.send(this.lines(), false);
  }

  protected async reset(): Promise<void> {
    await this.send([], true);
  }

  private async send(goals: string[], toModule: boolean): Promise<void> {
    if (this.saving()) return;
    this.saving.set(true);
    this.failed.set(false);
    try {
      const row = await this.api.setGoals(this.row().enrolmentId, goals, toModule);
      this.saved.emit(row);
      this.closed.emit();
    } catch (e) {
      // The server's limits are the screen's: the typed lines stay. A refused completion closes the editor, the sheet reloads.
      if (e instanceof GrpcError && e.code === GrpcStatus.INVALID_ARGUMENT && e.message === 'goals_count') {
        this.problem.set({ code: 'count' });
      } else if (e instanceof GrpcError && e.code === GrpcStatus.INVALID_ARGUMENT && e.message === 'goals_length') {
        this.problem.set(goalsProblem(this.lines()) ?? { code: 'length', line: 0 });
      } else if (e instanceof GrpcError && e.code === GrpcStatus.FAILED_PRECONDITION) {
        this.closed.emit();
      } else {
        console.warn('the individual goals did not save', e);
        this.failed.set(true);
      }
    } finally {
      this.saving.set(false);
    }
  }
}
