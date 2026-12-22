import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import {
  CompletionEntry,
  CompletionRow,
  CompletionServiceDefinition,
  GetCompletionsResponse,
  RecordCompletionsResponse,
  SelfModuleCompletion,
} from '../../../../gen/schulkern/epochs/v1/completions';
import { injectConnects } from '../../../core/rpc/connects';
import { EventStream } from '../../../core/rpc/events';

/** The live event of a completion recorded or changed (scopes: the office, every teacher and the circle of each student). */
const EVENT = 'schulkern.epochs.v1.CompletionsChanged';
/** The live events of a plan and of an offering that changed: a participant who is taken out of the module leaves the list (slice 2F.9). */
const PLAN_EVENT = 'schulkern.epochs.v1.PlanChanged';
const OFFERING_EVENT = 'schulkern.epochs.v1.OfferingChanged';

/**
 * The completions of an offering (CompletionService, slice 2F.1; board TeacherModule, tab *Abschluss*). `changes` moves with every
 * completion of anyone and every reload the stream asks for, so the panel loads again ("live").
 */
@Injectable()
export class CompletionApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = CompletionServiceDefinition;
  readonly changes = signal(0);
  /** What could not be saved while the socket was away is sent when this moves. */
  readonly connects = injectConnects();

  constructor() {
    const events = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [
      events?.of(EVENT).subscribe(bump),
      events?.of(PLAN_EVENT).subscribe(bump),
      events?.of(OFFERING_EVENT).subscribe(bump),
      events?.snapshots.subscribe(bump),
    ];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }

  get(offeringId: string): Promise<GetCompletionsResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.getCompletions, { offeringId }));
  }

  /** The completion of an approved self module (slice 2F.2). */
  getSelf(selfModuleId: string): Promise<SelfModuleCompletion> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.getSelfModuleCompletion, { selfModuleId }),
    ).then((r) => r.completion!);
  }

  recordSelf(selfModuleId: string, status: number, comment: string): Promise<SelfModuleCompletion> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.recordSelfModuleCompletion, {
        idempotencyKey: crypto.randomUUID(),
        selfModuleId,
        status,
        comment,
      }),
    ).then((r) => r.completion!);
  }

  record(offeringId: string, entries: CompletionEntry[]): Promise<RecordCompletionsResponse> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.recordCompletions, {
        idempotencyKey: crypto.randomUUID(),
        offeringId,
        entries,
      }),
    );
  }

  /** Sets the individual learning goals of one participant, or takes them back (slice 2F.5); the row as the sheet shows it. */
  setGoals(enrolmentId: string, goals: string[], toModule: boolean): Promise<CompletionRow> {
    return firstValueFrom(
      this.transport.request(this.service, this.service.methods.setIndividualGoals, {
        idempotencyKey: crypto.randomUUID(),
        enrolmentId,
        goals,
        toModule,
      }),
    ).then((r) => r.row!);
  }
}
