import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  CompletionServiceDefinition,
  GetMyCompletionsResponse,
  GoalLevel,
  ReflectionReview,
  SelfReflection,
} from '../../../../gen/schulkern/epochs/v1/completions';
import { EventStream } from '../../../core/rpc/events';

/** The live events of a completion recorded or changed and of a self-reflection saved (scope: the circle of the student). */
const EVENTS = ['schulkern.epochs.v1.CompletionsChanged', 'schulkern.epochs.v1.SelfReflectionChanged'];

/**
 * The student's side of CompletionService (slice 2F.3; boards Completions and SelfReflection): her completions per epoch and the
 * self-reflection of one enrolment. `changes` moves with every completion and self-reflection event and every reload the stream
 * asks for, so the pages load again ("live").
 */
@Injectable()
export class MyCompletionsApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = CompletionServiceDefinition;
  readonly changes = signal(0);

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [...EVENTS.map((e) => events?.of(e).subscribe(bump)), events?.snapshots.subscribe(bump)];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }

  /** The completions of the student ("" for the caller's own record) in the school year of an epoch, "" for the current one. */
  mine(studentId: string, epochId = ''): Promise<GetMyCompletionsResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.getMyCompletions, { studentId, epochId }),
    );
  }

  reflection(enrolmentId: string): Promise<SelfReflection> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.getSelfReflection, { enrolmentId }),
    ).then((r) => r.reflection!);
  }

  save(
    enrolmentId: string,
    goalLevels: GoalLevel[],
    answers: string[],
    review: ReflectionReview,
  ): Promise<SelfReflection> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.saveSelfReflection, {
        idempotencyKey: crypto.randomUUID(),
        enrolmentId,
        goalLevels,
        answers,
        review,
      }),
    ).then((r) => r.reflection!);
  }
}
