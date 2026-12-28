import { ChangeDetectionStrategy, Component, computed, effect, inject, input, signal, untracked } from '@angular/core';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { CompletionProgress } from '../../../../gen/schulkern/epochs/v1/evaluation';
import { I18n } from '../../../core/i18n/i18n';
import { Button } from '../../../ui/button';
import { Chip } from '../../../ui/chip';
import { EffectLine } from '../../../ui/effect-line';
import { Icon } from '../../../ui/icon';
import { EvaluationApi } from '../evaluation/evaluation.api';
import { date } from '../teacher/offering-labels';

/**
 * *Abschlüsse Epoche 2* in a coachee's plan (board CoachPlans, slice 2F.10; REQ-CUST-ACAD-018; UJ-16.S55, E45): how many completions of
 * the epoch are open and *Eltern benachrichtigen*, which works once nothing is open and once per epoch. The card shows from the closing
 * week on (`due`), or as soon as everything is recorded; it follows live.
 */
@Component({
  selector: 'sk-completion-progress',
  imports: [Button, Chip, EffectLine, Icon],
  providers: [EvaluationApi],
  templateUrl: './completion-progress.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class CompletionProgressCard {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(EvaluationApi);

  readonly studentId = input.required<string>();
  readonly epochId = input.required<string>();
  readonly firstName = input.required<string>();

  protected readonly progress = signal<CompletionProgress | undefined>(undefined);
  protected readonly sending = signal(false);
  protected readonly failed = signal(false);
  /** The refusal: everything in the plan came with a copy, and the family sees it only once it is confirmed. */
  protected readonly unconfirmed = signal(false);
  /** True right after this coach told the guardians: the status line says so. */
  protected readonly sent = signal(false);
  private key = crypto.randomUUID();

  protected readonly line = computed(() => {
    const p = this.progress();
    if (!p) return '';
    if (p.parentsNotifiedOn) {
      const day = date(p.parentsNotifiedOn, true);
      return p.parentsNotifiedBy
        ? this.i18n.t('epochs.done.told.by', { date: day, name: p.parentsNotifiedBy })
        : this.i18n.t('epochs.done.told.auto', { date: day });
    }
    if (p.open > 0) return this.i18n.t(p.open === 1 ? 'epochs.done.open.one' : 'epochs.done.open', { n: p.open });
    return this.i18n.t('epochs.done.untold');
  });
  /** What happens without a click: the first day of the next epoch, or of the next one while it is not planned. */
  protected readonly auto = computed(() => {
    const p = this.progress();
    if (!p) return '';
    const first = this.firstName();
    if (!p.nextEpochFirstDay)
      return this.i18n.t(p.open > 0 ? 'epochs.done.why.later' : 'epochs.done.auto.later', {
        first,
        epoch: p.epochNumber,
      });
    return this.i18n.t(p.open > 0 ? 'epochs.done.why' : 'epochs.done.auto', {
      first,
      epoch: p.epochNumber,
      date: date(p.nextEpochFirstDay, true),
      next: p.nextEpochNumber,
    });
  });
  protected readonly names = computed(() => (this.progress()?.guardianNames ?? []).join(', '));

  constructor() {
    effect(() => {
      this.api.changes();
      this.studentId();
      this.epochId();
      untracked(() => void this.load());
    });
  }

  private async load(): Promise<void> {
    const student = this.studentId();
    const epoch = this.epochId();
    if (this.progress() && (this.progress()!.studentId !== student || this.progress()!.epochId !== epoch)) {
      this.progress.set(undefined);
      this.sent.set(false);
      this.failed.set(false);
    }
    try {
      const p = await this.api.progress(student, epoch);
      if (student === this.studentId() && epoch === this.epochId()) this.progress.set(p);
    } catch (e) {
      console.warn('the progress of the completions did not load', e);
      // Someone who may not see it sees nothing.
      if (e instanceof GrpcError && e.code === GrpcStatus.PERMISSION_DENIED) this.progress.set(undefined);
    }
  }

  protected async notify(): Promise<void> {
    const p = this.progress();
    if (!p || p.open > 0 || p.parentsNotifiedOn || this.sending()) return;
    this.sending.set(true);
    this.failed.set(false);
    try {
      const told = await this.api.notifyParents(this.key, p.studentId, p.epochId);
      this.progress.set(told);
      this.sent.set(true);
    } catch (e) {
      console.warn('the parents were not told', e);
      this.unconfirmed.set(e instanceof GrpcError && e.message === 'plan_not_confirmed');
      this.failed.set(true);
      // Somebody else may have told them, or a module is open again: the card shows what holds.
      void this.load();
    } finally {
      this.key = crypto.randomUUID();
      this.sending.set(false);
    }
  }
}
