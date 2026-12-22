import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import type { LocalDate } from '../../../../gen/schulkern/common/v1/types';
import {
  CompletionServiceDefinition,
  MyGoal,
  PlanReflections,
  TimeLog,
} from '../../../../gen/schulkern/epochs/v1/completions';
import { ModuleSatisfaction, QuestionAnswer, StatementAnswer } from '../../../../gen/schulkern/epochs/v1/reflections';
import { EventStream } from '../../../core/rpc/events';

/** The live events of a weekly or epoch reflection or a goal saved, of a time entry saved or deleted and of a completion recorded (slice 2F.4). */
const EVENTS = [
  'schulkern.epochs.v1.PlanNotesChanged',
  'schulkern.epochs.v1.TimeLogChanged',
  // The completion of a self module recorded locks its time log.
  'schulkern.epochs.v1.CompletionsChanged',
  // An enrolment, a withdrawal or a decision on a self module changes the modules of the weekly reflection.
  'schulkern.epochs.v1.PlanChanged',
  // The school changed the questions of the reflection (slice 2F.11): an entry without an answer shows the new ones.
  'schulkern.epochs.v1.ReflectionCatalogChanged',
];

/**
 * The notes of a student's epoch (slice 2F.4; boards SelfReflection, MyWeek, CoachPlans, SelfModule, SelfModuleReview): the weekly and
 * epoch reflections, the goal *Mein Ziel* and the time log of a self module. `changes` moves with every such event and every reload the
 * stream asks for, so the open screens load again ("live").
 */
@Injectable()
export class PlanNotesApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = CompletionServiceDefinition;
  readonly changes = signal(0);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [...EVENTS.map((e) => events?.of(e).subscribe(bump)), events?.snapshots.subscribe(bump)];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }

  /** The reflections of the student ("" for the caller's own record) for an epoch ("" for the running one). */
  reflections(studentId: string, epochId: string): Promise<PlanReflections> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.getPlanReflections, { studentId, epochId }),
    ).then((r) => r.reflections!);
  }

  /** Saves the given answers of the week that starts on `weekStart`, or of the epoch (no week); every other answer stays. */
  saveReflection(
    studentId: string,
    epochId: string,
    weekStart: LocalDate | undefined,
    given: {
      catalogId: string;
      moduleLevels: ModuleSatisfaction[];
      statements: StatementAnswer[];
      texts: QuestionAnswer[];
    },
  ): Promise<PlanReflections> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.savePlanReflection, {
        idempotencyKey: crypto.randomUUID(),
        studentId,
        epochId,
        weekStart,
        answers: [],
        ...given,
      }),
    ).then((r) => r.reflections!);
  }

  goal(studentId: string, epochId: string): Promise<MyGoal> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.getMyGoal, { studentId, epochId }),
    ).then((r) => r.goal!);
  }

  saveGoal(studentId: string, epochId: string, goal: string): Promise<MyGoal> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.saveMyGoal, {
        idempotencyKey: crypto.randomUUID(),
        studentId,
        epochId,
        goal,
      }),
    ).then((r) => r.goal!);
  }

  timeLog(selfModuleId: string): Promise<TimeLog> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getTimeLog, { selfModuleId })).then(
      (r) => r.log!,
    );
  }

  /** Adds an entry, or changes the one in `entryId`. */
  saveEntry(
    selfModuleId: string,
    entryId: string,
    workedOn: LocalDate,
    minutes: number,
    note: string,
  ): Promise<TimeLog> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.saveTimeEntry, {
        idempotencyKey: crypto.randomUUID(),
        selfModuleId,
        entryId,
        workedOn,
        minutes,
        note,
      }),
    ).then((r) => r.log!);
  }

  deleteEntry(selfModuleId: string, entryId: string): Promise<TimeLog> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.deleteTimeEntry, {
        idempotencyKey: crypto.randomUUID(),
        selfModuleId,
        entryId,
      }),
    ).then((r) => r.log!);
  }
}
