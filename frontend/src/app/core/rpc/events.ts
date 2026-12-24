import { DestroyRef, Injectable, inject } from '@angular/core';
import { GrpcStatus, NG_GO_RPC_CLIENT } from 'nggorpc';
import { Observable, Subject, Subscription, filter } from 'rxjs';
import { Event, SubscribeResponse, EventServiceDefinition } from '../../../gen/schulkern/events/v1/events';
import { LostReads } from './call-queue';

/**
 * The live event of a changed half-day timetable (scopes: the student's family, the office, every teacher): the pages that show
 * what lies outside a child's half-days load again. It comes only while the feature that keeps the half-days is on (milestone 5B).
 */
export const HALF_DAYS_EVENT = 'schulkern.schedules.v1.ScheduleChanged';

/**
 * The live stream of the signed-in person (EventService.Subscribe, REALTIME-AND-TRANSPORT §2): one
 * resilient stream per shell, resumed after a reconnect from the last published_seq it applied, so
 * nothing is lost and nothing comes twice. The envelope is all the shell knows: a feature's lazy
 * store takes the events of its type (`of(type)`) and decodes the payload itself; on `snapshots`
 * it reloads through its unary RPCs (more missed than the server replays, or a restored server).
 */
@Injectable()
export class EventStream {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly events = new Subject<Event>();
  private readonly snapshot = new Subject<void>();
  private subscription: Subscription | null = null;
  private readonly cursor = new EventCursor();
  private readonly lostReads = inject(LostReads, { optional: true });

  /** Emits when the stores must reload. */
  readonly snapshots: Observable<void> = this.snapshot.asObservable();

  constructor() {
    inject(DestroyRef).onDestroy(() => this.stop());
  }

  /** Every event, for a page that shows what all features know (the calendar of a child). */
  readonly all: Observable<Event> = this.events.asObservable();

  /** The events of one type, in published order. */
  of(type: string): Observable<Event> {
    return this.events.pipe(filter((event) => event.type === type));
  }

  /** Opens the stream; a second call does nothing. */
  start(): void {
    if (this.subscription) return;
    this.subscription = this.transport
      .resilientStream(
        EventServiceDefinition,
        EventServiceDefinition.methods.subscribe,
        () => ({ lastSeenPubSeq: this.cursor.resumeFrom() }),
        // A stream the server reset for falling behind resumes like one cut by a reconnect.
        { retryOn: [GrpcStatus.UNAVAILABLE, GrpcStatus.RESOURCE_EXHAUSTED] },
      )
      .subscribe({
        next: (batch) => this.apply(batch),
        error: (error: unknown) => console.warn('the event stream ended', error),
      });
  }

  /** Closes the stream (sign-out, leaving the shell). */
  stop(): void {
    this.subscription?.unsubscribe();
    this.subscription = null;
  }

  private apply(batch: SubscribeResponse): void {
    const fresh = this.cursor.take(batch);
    // The connection took a read with it: the event that asked for it was heard and its answer never came, so the pages read everything again. Now is
    // the time to ask: the stream resumes the moment the connection breaks, before the read has failed.
    if (fresh === null || this.lostReads?.any) {
      this.lostReads?.clear();
      this.snapshot.next();
    } else for (const event of fresh) this.events.next(event);
  }
}

/**
 * Where a browser stands in the stream: the published_seq up to which it has everything. It drops
 * what it has already applied (a replay after a resume can repeat an event) and moves to the head of
 * every batch, so the next resume starts there.
 */
export class EventCursor {
  lastSeen = 0n;
  private connected = false;

  /**
   * The position a (re)connect sends. 0 means "a fresh client, nothing to replay" to the server, so a
   * client that has been connected to an empty log (head 0) must not send it: an event published
   * while the stream was down would be lost. It sends -1, which the server answers with a reload.
   */
  resumeFrom(): bigint {
    return this.connected && this.lastSeen === 0n ? -1n : this.lastSeen;
  }

  /** The events of a batch that are new, in order; null when the stores must reload instead. */
  take(batch: SubscribeResponse): Event[] | null {
    this.connected = true;
    if (batch.snapshotRequired) {
      this.lastSeen = batch.head;
      return null;
    }
    const fresh: Event[] = [];
    for (const event of batch.events) {
      if (event.publishedSeq <= this.lastSeen) continue;
      this.lastSeen = event.publishedSeq;
      fresh.push(event);
    }
    if (batch.head > this.lastSeen) this.lastSeen = batch.head;
    return fresh;
  }
}
