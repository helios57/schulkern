import { DestroyRef, Injectable, Signal, inject, signal } from '@angular/core';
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
import { SavedText } from '../../../core/drafts/draft-field';
import { injectConnects } from '../../../core/rpc/connects';
import { EventStream } from '../../../core/rpc/events';
import { SETTINGS_CHANGED } from '../../../core/rpc/session.store';

/** The live event of a feedback saved (entity: the offering) and of a year summary saved (entity: the student). */
const FEEDBACK = 'schulkern.epochs.v1.OfferingFeedbackChanged';
const SUMMARY = 'schulkern.epochs.v1.YearSummaryChanged';

/** What a screen shows of the texts that save as they are typed: only their events make it load again. */
export interface Shown {
  offering?(offeringId: string): boolean;
  student?(studentId: string): boolean;
}

/** The live events that move what EvaluationService answers: an entry, a change of a plan, the notices of an epoch, the settings
 * (the school's levels among them). */
const EVENTS = [
  'schulkern.epochs.v1.CompletionsChanged',
  'schulkern.epochs.v1.PlanChanged',
  'schulkern.epochs.v1.CompletionProgressChanged',
  'schulkern.epochs.v1.CompletionRemindersChanged',
  'schulkern.epochs.v1.LevelEvaluationsChanged',
  SETTINGS_CHANGED,
];

/**
 * What follows the completions of an epoch (slice 2F.10; REQ-CUST-ACAD-018): the reminders of open completions as a setting of the
 * school, how far the completions of a coachee's epoch are and *Eltern benachrichtigen*; the evaluation of each level and the feedback of
 * an offering (slice 2F.12; REQ-CUST-ACAD-051). `changes` moves with every event that may
 * change an answer and every reload the stream asks for, so the screens load again ("live"). A feedback and a year summary are saved with
 * every letter typed anywhere in the school, so a screen that shows some names them (`follow`) and loads only for those.
 */
@Injectable()
export class EvaluationApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = EvaluationServiceDefinition;
  private readonly events = inject(EventStream, { optional: true });
  readonly changes = signal(0);
  /** A text that could not be saved while the socket was away is sent when this moves (DraftField.resume). */
  readonly connects = injectConnects();

  constructor() {
    const events = this.events;
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [...EVENTS.map((e) => events?.of(e).subscribe(bump)), events?.snapshots.subscribe(bump)];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }

  /** Moves with a feedback or a year summary saved that the screen shows, until `destroyed`. */
  follow(shown: Shown, destroyed: DestroyRef): Signal<number> {
    const texts = signal(0);
    const on = (type: string, shows?: (id: string) => boolean) =>
      shows && this.events?.of(type).subscribe((e) => shows(e.entityId) && texts.update((n) => n + 1));
    const subs = [on(FEEDBACK, shown.offering), on(SUMMARY, shown.student)];
    destroyed.onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
    return texts;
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

  /** Saves the evaluation of some levels in one step (`opened` are the same levels as they were when chosen); every level after the save and when the server saved it. */
  saveLevels(
    idempotencyKey: string,
    levels: LevelEvaluation[],
    opened: LevelEvaluation[],
  ): Promise<{ levels: LevelEvaluation[]; savedAt: Date | undefined }> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.saveLevelEvaluation, {
        idempotencyKey,
        levels,
        opened,
      }),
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

  /**
   * Saves the general part (undefined leaves it), with the version it is based on, and the sentences of some participants; ABORTED "stale"
   * when another person saved one of them since.
   */
  saveFeedback(
    offeringId: string,
    general: SavedText | undefined,
    entries: FeedbackEntry[],
  ): Promise<OfferingFeedback> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.saveOfferingFeedback, {
        idempotencyKey: crypto.randomUUID(),
        offeringId,
        generalText: general?.text,
        generalVersion: general?.version ?? 0n,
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

  /** Saves a new text of a year summary; ABORTED "stale" when another person saved since `s` was read. */
  saveSummary(s: YearSummary, text: string, rowVersion: bigint): Promise<YearSummary> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.saveYearSummary, {
        idempotencyKey: crypto.randomUUID(),
        studentId: s.studentId,
        moduleId: s.moduleId,
        academicYearId: s.academicYearId,
        text,
        rowVersion,
      }),
    ).then((r) => r.summary!);
  }
}
