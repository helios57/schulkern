import { DestroyRef, Injectable, Signal, computed, effect, inject, signal, untracked } from '@angular/core';
import { GrpcError, GrpcStatus } from 'nggorpc';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import {
  MarkRollCallRequest,
  MarkRollCallResponse,
  RollCallEntry,
  RollCallMark,
  RollCallState,
} from '../../../gen/schulkern/safety/v1/roll_call';
import { deviceNow } from '../../core/browser-clock';
import { zurichTime } from '../../core/format/zurich-time';
import { OfflineVault, Safe } from '../../core/offline-vault/offline-vault';

/** What the desk needs of the signed-in area; without it everything waits. */
export interface RollPort {
  readonly connected: Signal<boolean>;
  mark(request: MarkRollCallRequest): Promise<MarkRollCallResponse>;
}

/** A tick of this device that no list from the school holds yet. */
export interface RollStep {
  readonly id: string;
  readonly day: LocalDate;
  readonly part: number;
  readonly mark: RollCallMark;
  /** The child as the list named her, for what was not taken. */
  readonly name: string;
  /** The clock of the device at the tap. */
  readonly at: number;
  readonly sent: boolean;
}

const SAFE = 'roll-call';
/** The pauses before what could not be sent is tried again while there is a connection; the last one goes on. */
const AGAIN_MS = [1000, 2000, 4000, 8000, 15_000];

/** The answers that say that the network or the server is gone, not that the tick is wrong. */
const lost = (error: unknown) =>
  !(error instanceof GrpcError) ||
  [GrpcStatus.UNAVAILABLE, GrpcStatus.CANCELLED, GrpcStatus.DEADLINE_EXCEEDED, GrpcStatus.UNAUTHENTICATED].includes(
    error.code,
  );

const same = (a: LocalDate, b: LocalDate | undefined) =>
  !!b && a.year === b.year && a.month === b.month && a.day === b.day;

/** A child with the ticks of this device on top of what the school said last: the last one holds, as on the server (rollcall_verdict.go). */
export function withSteps(e: RollCallEntry, steps: readonly RollStep[], me: string): RollCallEntry {
  let out = e;
  const hers = steps.filter((s) => s.mark.studentId === e.studentId);
  // The list names the last tick of everybody: it knows this one of the device, and those before it.
  for (const s of hers.slice(hers.map((x) => e.marks.includes(x.id)).lastIndexOf(true) + 1)) {
    const others = out.marks.filter((id) => !s.mark.replaces.includes(id));
    const clock = zurichTime(new Date(s.at).toISOString());
    // Somebody else has said something since: a tick that waited is older.
    if (others.length > 0 && out.clock > clock) continue;
    const open = s.mark.state === RollCallState.ROLL_CALL_STATE_OPEN;
    out = {
      ...out,
      state: s.mark.state,
      by: open ? '' : me,
      clock: open ? '' : clock,
      arrived: s.mark.arrived,
      marks: [...others, s.id],
      // Her word decides what two others said.
      seenBy: '',
      missedBy: '',
    };
  }
  return out;
}

/**
 * The ticks of this device (REQ-CUST-SAFE-001; UJ-09.E5): each shows at once, waits in the offline vault, and goes out as soon as there is a network, once and with
 * the time of the tap. It lives as long as the page of the app, so whoever goes to another page meanwhile loses nothing.
 */
@Injectable({ providedIn: 'root' })
export class RollDesk {
  private readonly vault = inject(OfflineVault);
  private readonly port = signal<RollPort | undefined>(undefined);
  private readonly steps = signal<readonly RollStep[]>([]);
  private safe: Promise<Safe> | undefined;
  private sending = false;
  /** Whether the ticks go out one by one: a call with several of them was refused, and the others are not to be lost with the one that was wrong. */
  private single = false;
  private tries = 0;
  private retry: ReturnType<typeof setTimeout> | undefined;

  readonly connected = computed(() => this.port()?.connected() ?? false);
  /** How many ticks the school does not have yet. */
  readonly waiting = computed(() => this.steps().filter((s) => !s.sent).length);
  /** One of them says that a child is missing: nobody has been told of her. */
  readonly alarmWaits = computed(() =>
    this.steps().some((s) => !s.sent && s.mark.state === RollCallState.ROLL_CALL_STATE_MISSING),
  );
  /** The names of whose ticks the school did not take, since the last tap. */
  readonly refused = signal<readonly string[]>([]);

  constructor() {
    effect(() => {
      if (this.connected() && this.waiting() > 0) untracked(() => void this.flush());
    });
    // Signed out: what waited went with the vault.
    effect(() => {
      if (this.vault.waiting() === 0) untracked(() => this.steps.update((list) => list.filter((s) => s.sent)));
    });
    inject(DestroyRef).onDestroy(() => clearTimeout(this.retry));
  }

  /** The signed-in area is there, or gone. */
  use(port: RollPort | undefined): void {
    this.port.set(port);
  }

  /** A page that opens before the red bar has its connection. */
  attach(port: RollPort): void {
    if (!untracked(this.port)) this.port.set(port);
  }

  /** The ticks of a half-day that no list holds yet, in their order. */
  of(day: LocalDate | undefined, part: number): readonly RollStep[] {
    return this.steps().filter((s) => s.part === part && same(s.day, day));
  }

  async add(day: LocalDate, part: number, mark: Omit<RollCallMark, 'id' | 'agoMs'>, name: string): Promise<void> {
    this.refused.set([]);
    const at = deviceNow().getTime();
    const step: RollStep = {
      id: crypto.randomUUID(),
      day,
      part,
      name,
      at,
      sent: false,
      mark: { ...mark, id: '', agoMs: 0n },
    };
    const full = { ...step, mark: { ...step.mark, id: step.id } };
    const value = MarkRollCallRequest.encode({ day, part, marks: [{ ...full.mark, agoMs: BigInt(at) }] }).finish();
    // A safe that is empty may be gone by the next tick: then a new one takes it. After the end of the session nothing does.
    const keep = async () => (await (this.safe ??= this.vault.open(SAFE, 0))).add({ id: step.id, value });
    if (!(await keep())) {
      this.safe = undefined;
      if (!(await keep())) return;
    }
    this.steps.update((list) => [...list, full]);
  }

  /** The ticks that the school had before a list was asked for: the list holds them. */
  sentNow(): ReadonlySet<string> {
    return new Set(
      this.steps()
        .filter((s) => s.sent)
        .map((s) => s.id),
    );
  }
  settle(ids: ReadonlySet<string>): void {
    if (ids.size > 0) this.steps.update((list) => list.filter((s) => !ids.has(s.id)));
  }

  private async flush(): Promise<void> {
    if (this.sending) return;
    this.sending = true;
    try {
      for (let next = this.next(); next && this.connected(); next = this.next()) {
        const { day, part } = next;
        const batch = this.of(day, part)
          .filter((s) => !s.sent)
          .slice(0, this.single ? 1 : 100);
        const now = deviceNow().getTime();
        const marks = batch.map((s) => ({ ...s.mark, agoMs: BigInt(Math.max(0, now - s.at)) }));
        try {
          const { notTaken } = await this.port()!.mark({ day, part, marks });
          const left = new Set(notTaken.map((x) => x.id));
          await this.done(
            batch.filter((s) => !left.has(s.id)),
            true,
          );
          await this.leave(batch.filter((s) => left.has(s.id)));
        } catch (error) {
          if (lost(error)) {
            this.again();
            return;
          }
          if (batch.length > 1) {
            this.single = true;
            continue;
          }
          console.warn('a tick was not taken', error);
          await this.leave(batch);
        }
        this.tries = 0;
      }
      this.single = false;
    } finally {
      this.sending = false;
    }
  }

  private next(): RollStep | undefined {
    return this.steps().find((s) => !s.sent);
  }

  /** What the school does not take any more: it goes, and the page says whom it was about. */
  private async leave(batch: readonly RollStep[]): Promise<void> {
    if (batch.length === 0) return;
    this.refused.update((r) => [...new Set([...r, ...batch.map((s) => s.name)])]);
    // The school does not know them, so no later tick can name them.
    const gone = new Set(batch.map((s) => s.id));
    this.steps.update((list) =>
      list.map((s) => ({ ...s, mark: { ...s.mark, replaces: s.mark.replaces.filter((id) => !gone.has(id)) } })),
    );
    await this.done(batch, false);
  }

  private async done(batch: readonly RollStep[], sent: boolean): Promise<void> {
    const ids = new Set(batch.map((s) => s.id));
    this.steps.update((list) =>
      sent ? list.map((s) => (ids.has(s.id) ? { ...s, sent } : s)) : list.filter((s) => !ids.has(s.id)),
    );
    await (await this.safe)?.remove([...ids]);
  }

  private again(): void {
    clearTimeout(this.retry);
    this.retry = setTimeout(() => void this.flush(), AGAIN_MS[Math.min(this.tries++, AGAIN_MS.length - 1)]);
  }
}
