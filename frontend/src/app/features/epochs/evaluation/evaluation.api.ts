import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  CompletionProgress,
  CompletionReminders,
  EvaluationServiceDefinition,
} from '../../../../gen/schulkern/epochs/v1/evaluation';
import { EventStream } from '../../../core/rpc/events';

/** The live events that move what EvaluationService answers: an entry, a change of a plan, the notices of an epoch, the settings. */
const EVENTS = [
  'schulkern.epochs.v1.CompletionsChanged',
  'schulkern.epochs.v1.PlanChanged',
  'schulkern.epochs.v1.CompletionProgressChanged',
  'schulkern.epochs.v1.CompletionRemindersChanged',
];

/**
 * What follows the completions of an epoch (slice 2F.10; REQ-CUST-ACAD-018): the reminders of open completions as a setting of the
 * school, how far the completions of a coachee's epoch are and *Eltern benachrichtigen*. `changes` moves with every event that may
 * change an answer and every reload the stream asks for, so the screens load again ("live").
 */
@Injectable()
export class EvaluationApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = EvaluationServiceDefinition;
  readonly changes = signal(0);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [...EVENTS.map((e) => events?.of(e).subscribe(bump)), events?.snapshots.subscribe(bump)];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }

  /** The reminders that hold. */
  reminders(): Promise<CompletionReminders> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getCompletionReminders, {})).then(
      (r) => r.reminders!,
    );
  }

  /** Saves the reminders; the ones that hold after the save and when the server saved them. */
  async saveReminders(
    idempotencyKey: string,
    reminders: CompletionReminders,
  ): Promise<{ reminders: CompletionReminders; savedAt: Date | undefined }> {
    const r = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.saveCompletionReminders, { idempotencyKey, reminders }),
    );
    return { reminders: r.reminders!, savedAt: r.savedAt };
  }

  /** How far the completions of a coachee's epoch are. */
  progress(studentId: string, epochId: string): Promise<CompletionProgress> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.getCompletionProgress, { studentId, epochId }),
    ).then((r) => r.progress!);
  }

  /** *Eltern benachrichtigen*. */
  notifyParents(idempotencyKey: string, studentId: string, epochId: string): Promise<CompletionProgress> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.notifyParents, { idempotencyKey, studentId, epochId }),
    ).then((r) => r.progress!);
  }
}
