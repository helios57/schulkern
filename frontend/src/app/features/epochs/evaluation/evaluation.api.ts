import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  CompletionProgress,
  CompletionReminders,
  EvaluationServiceDefinition,
  FeedbackEntry,
  GetStudentFeedbackResponse,
  LevelEvaluation,
  OfferingFeedback,
  YearSummary,
} from '../../../../gen/schulkern/epochs/v1/evaluation';
import { EventStream } from '../../../core/rpc/events';

/** The live events that move what EvaluationService answers: an entry, a change of a plan, the notices of an epoch, the settings. */
const EVENTS = [
  'schulkern.epochs.v1.CompletionsChanged',
  'schulkern.epochs.v1.PlanChanged',
  'schulkern.epochs.v1.CompletionProgressChanged',
  'schulkern.epochs.v1.CompletionRemindersChanged',
  'schulkern.epochs.v1.LevelEvaluationsChanged',
  'schulkern.epochs.v1.OfferingFeedbackChanged',
  'schulkern.epochs.v1.YearSummaryChanged',
];

/**
 * What follows the completions of an epoch (slice 2F.10; REQ-CUST-ACAD-018): the reminders of open completions as a setting of the
 * school, how far the completions of a coachee's epoch are and *Eltern benachrichtigen*; the evaluation of each level and the feedback of
 * an offering (slice 2F.12; REQ-CUST-ACAD-051). `changes` moves with every event that may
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

  /** Every level with its evaluation, in the order of the grades. */
  levels(): Promise<LevelEvaluation[]> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.listLevelEvaluations, {})).then(
      (r) => r.levels,
    );
  }

  /** Saves the evaluation of some levels in one step; every level after the save and when the server saved it. */
  saveLevels(
    idempotencyKey: string,
    levels: LevelEvaluation[],
  ): Promise<{ levels: LevelEvaluation[]; savedAt: Date | undefined }> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.saveLevelEvaluation, { idempotencyKey, levels }),
    ).then((r) => ({ levels: r.levels, savedAt: r.savedAt }));
  }

  /** Whether the student ("" for the caller's own record) has *Abschlüsse*; false on a feedback level. */
  hasCompletions(studentId: string): Promise<boolean> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.getMyEvaluation, { studentId }),
    ).then((r) => r.completions);
  }

  /** The feedback of an offering. */
  feedback(offeringId: string): Promise<OfferingFeedback> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.getOfferingFeedback, { offeringId }),
    ).then((r) => r.feedback!);
  }

  /** Saves the general part (undefined leaves it) and the sentences of some participants. */
  saveFeedback(
    offeringId: string,
    generalText: string | undefined,
    entries: FeedbackEntry[],
  ): Promise<OfferingFeedback> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.saveOfferingFeedback, {
        idempotencyKey: crypto.randomUUID(),
        offeringId,
        generalText,
        entries,
      }),
    ).then((r) => r.feedback!);
  }

  /** The feedback of the offerings a student attends in an epoch. */
  studentFeedback(studentId: string, epochId: string): Promise<GetStudentFeedbackResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.getStudentFeedback, { studentId, epochId }),
    );
  }

  /** The year summary of a participant of an offering, for the offering's module and school year (slice 2F.13). */
  summary(studentId: string, offeringId: string): Promise<YearSummary> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.getYearSummary, { studentId, offeringId }),
    ).then((r) => r.summary!);
  }

  /** Saves a year summary. */
  saveSummary(studentId: string, moduleId: string, academicYearId: string, text: string): Promise<YearSummary> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.saveYearSummary, {
        idempotencyKey: crypto.randomUUID(),
        studentId,
        moduleId,
        academicYearId,
        text,
      }),
    ).then((r) => r.summary!);
  }
}
