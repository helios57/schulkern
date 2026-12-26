import { GrpcError, GrpcStatus, RpcInterceptor } from 'nggorpc';
import { Observable, Subscriber, Subscription } from 'rxjs';

/**
 * How many streams one connection holds: `MaxConcurrentStreams` of the server (backend/internal/httpapi/rpc.go, AGENTS.md §5), which
 * refuses the next one. This is the one place in the frontend that names the number.
 */
export const MAX_STREAMS = 8;

/** The verbs of the calls that only read; every other call is a command. A check that stores its result is one too (CheckAccessLog). */
const READS = /^(Get|List|Search|Find|Count|Export|DryRun|Quote|Preview|CheckYearReportSentences|WhoAmI)/;

/**
 * The commands without an idempotency key: they are never sent twice. A Go test (backend/internal/apidocs) keeps the list equal to the
 * proto files.
 */
const ONCE =
  /^(ApplyCatalogImport|ApplyMealImport|ApplyRoster|CheckAccessLog|CreateCalendarFeed|CreatePersonCalendarFeed|MarkAnnouncementRead|MarkEvacuation|MarkNotificationsRead|MarkRollCall|MarkThreadRead|OpenEmergencyCard|PairDevice|PrintLogins|ReadHealthInSingleCase|ReadParentsNote|RenewCalendarFeed|RenewPersonCalendarFeed|RenewPush|RevealLogin|RevokeDevice|Send|SetAppearance|SetDeviceDays|SetNotificationPreference|SetPush)$/;

/** The waits before a refused call is sent again: about four seconds in all, longer than any answer of a page takes. */
const WAITS_MS = [100, 200, 400, 800, 1200, 1200];

/**
 * The server refused the stream because the connection holds too many: the tabs of a browser share one connection, and each counts only
 * its own calls. The words are the client library's for such a reset; a RESOURCE_EXHAUSTED a method answers has words of its own.
 */
const refused = (error: unknown): boolean =>
  error instanceof GrpcError &&
  error.code === GrpcStatus.RESOURCE_EXHAUSTED &&
  /^Resource exhausted$/.test(error.message);

/** The connection or the session is gone: what still waits must not be sent later, on another connection. */
const lost = (error: unknown): boolean =>
  error instanceof GrpcError && (error.code === GrpcStatus.UNAVAILABLE || error.code === GrpcStatus.UNAUTHENTICATED);

/**
 * Whether a page asked for something and lost the connection before the answer: what it shows may be older than the last event it heard. The event
 * stream then makes every page read again when it is back (events.ts).
 */
export class LostReads {
  private lost = false;

  get any(): boolean {
    return this.lost;
  }

  note(): void {
    this.lost = true;
  }

  /** Every page reads again. */
  clear(): void {
    this.lost = false;
  }
}

interface Waiting {
  readonly out: Subscriber<Uint8Array>;
  readonly send: () => void;
}

/**
 * Keeps the calls of a tab within the streams of its connection (issue 383): one stream stays free for `EventService.Subscribe`, and a
 * unary call over the rest waits for its turn, first the commands (somebody clicked *Speichern*), then the reads, each in their order.
 * When a call fails because the connection or the session ended, the waiting ones fail with it. A call the server refuses because other
 * tabs fill the connection keeps its place, waits a moment and is sent again. Streams are never held back. A read that the connection took
 * with it is noted in lostReads.
 */
export function callQueue(limit = MAX_STREAMS - 1, lostReads?: LostReads): RpcInterceptor {
  let open = 0;
  const commands: Waiting[] = [];
  const reads: Waiting[] = [];

  const advance = () => {
    while (open < limit) {
      const next = commands.shift() ?? reads.shift();
      if (!next) return;
      next.send();
    }
  };

  return (info, next) => {
    if (info.kind !== 'unary') return next(info);
    const queue = READS.test(info.method) ? reads : commands;
    const again = !ONCE.test(info.method);
    return new Observable<Uint8Array>((out) => {
      let call: Subscription | undefined;
      let holds = false;
      let pause: ReturnType<typeof setTimeout> | undefined;
      const leave = () => {
        if (!holds) return;
        holds = false;
        open--;
        advance();
      };
      const waiting: Waiting = {
        out,
        send: () => {
          open++;
          holds = true;
          attempt(0);
        },
      };
      const attempt = (n: number): void => {
        call = next(info).subscribe({
          next: (answer) => out.next(answer),
          error: (error: unknown) => {
            if (again && refused(error) && n < WAITS_MS.length) {
              pause = setTimeout(() => attempt(n + 1), WAITS_MS[n]);
              return;
            }
            if (lost(error)) {
              if (reads.length > 0) lostReads?.note();
              for (const w of [...commands.splice(0), ...reads.splice(0)]) w.out.error(error);
            }
            leave();
            if (lost(error) && queue === reads) lostReads?.note();
            out.error(error);
          },
          complete: () => {
            leave();
            out.complete();
          },
        });
      };
      queue.push(waiting);
      advance();
      // The caller left (or has its answer): a waiting call is never sent, an open one is cancelled and gives its place away.
      return () => {
        const at = queue.indexOf(waiting);
        if (at >= 0) queue.splice(at, 1);
        clearTimeout(pause);
        call?.unsubscribe();
        leave();
      };
    });
  };
}
