import { DestroyRef, Injectable, Signal, computed, effect, inject, signal, untracked } from '@angular/core';
import { GrpcError, GrpcStatus } from 'nggorpc';
import {
  Evacuation,
  EvacuationKind,
  EvacuationMark,
  EvacuationPerson,
  EvacuationState,
  GetEvacuationListsResponse,
  GetEvacuationResponse,
  MarkEvacuationRequest,
  MarkEvacuationResponse,
  StartEvacuationRequest,
  StartEvacuationResponse,
  TurnIntoEmergencyRequest,
} from '../../../gen/schulkern/safety/v1/evacuation';
import { deviceNow } from '../../core/browser-clock';
import { zurichTime } from '../../core/format/zurich-time';
import { OfflineVault, Safe } from '../../core/offline-vault/offline-vault';
import { markToKeep, toKeep } from './alarm-kept';
import { AlarmStore } from './alarm-store';
import { Own, withOwn } from './stand';

/** What the desk needs of the signed-in area; without it (no network, no session) everything waits. */
export interface AlarmPort {
  readonly connected: Signal<boolean>;
  get(id: string): Promise<GetEvacuationResponse>;
  start(request: StartEvacuationRequest): Promise<StartEvacuationResponse>;
  turn(request: TurnIntoEmergencyRequest): Promise<void>;
  mark(request: MarkEvacuationRequest): Promise<MarkEvacuationResponse>;
}

/** The safe of the vault that holds the lists and what waits. */
export const SAFE = 'alarm';
/** How long the list of an alarm stays on the device after it was read last. */
export const LIST_MS = 12 * 60 * 60 * 1000;
/** How long a call may take before it is given up and made again: every step counts once, however often it is sent. */
const CALL_MS = 10_000;
/** The pauses before what could not be sent or read is tried again while there is a connection; the last one goes on. */
const AGAIN_MS = [1000, 2000, 4000, 8000, 15_000];
/** How many ticks go out in one call. */
const BATCH = 100;
/** How long an alarm stays alive without a start or a tick, as on the server. */
const QUIET_MS = 30 * 60 * 1000;

type Doing =
  | { kind: 'start'; request: StartEvacuationRequest }
  | { kind: 'turn'; request: TurnIntoEmergencyRequest }
  | { kind: 'mark'; alarm: string; mark: EvacuationMark };

/** Something she did on this device. In the vault its request holds the instant of the tap by the clock of the device where it is sent with how long ago. */
export type Step = Doing & {
  id: string;
  /** The clock of the device at the tap. */
  at: number;
  /** The time the page had run at the tap; undefined for a step that an earlier page made. */
  ran: number | undefined;
  /** The time at the school at the tap, as far as this device knows it. */
  clock: string;
  /** The server has it; it stays on the screen until the list that came afterwards holds it. */
  sent: boolean;
};

/** The time at the school stands before a step that outlives the page: "14:05". */
const CLOCK = 5;
const TEXT = new TextDecoder();

const CODES = { start: 1, turn: 2, mark: 3 } as const;

/** A step as the vault holds it: one byte for what it is, then the request. */
export function encodeStep(s: Step): Uint8Array {
  const agoMs = BigInt(s.at);
  const body =
    s.kind === 'start'
      ? StartEvacuationRequest.encode({ ...s.request, agoMs }).finish()
      : s.kind === 'turn'
        ? TurnIntoEmergencyRequest.encode({ ...s.request, agoMs }).finish()
        : MarkEvacuationRequest.encode({ evacuationId: s.alarm, marks: [{ ...s.mark, agoMs }] }).finish();
  const out = new Uint8Array(body.length + 1);
  out[0] = CODES[s.kind];
  out.set(body, 1);
  return out;
}

export function decodeStep(id: string, value: Uint8Array): Step {
  const body = value.subarray(1);
  const rest = { id, ran: undefined, sent: false, clock: '' };
  if (value[0] === CODES.start) {
    const request = StartEvacuationRequest.decode(body);
    return { ...rest, kind: 'start', request, at: Number(request.agoMs) };
  }
  if (value[0] === CODES.turn) {
    const request = TurnIntoEmergencyRequest.decode(body);
    return { ...rest, kind: 'turn', request, at: Number(request.agoMs) };
  }
  const { evacuationId, marks } = MarkEvacuationRequest.decode(body);
  return { ...rest, kind: 'mark', alarm: evacuationId, mark: marks[0]!, at: Number(marks[0]!.agoMs) };
}

/** An alarm as the page shows it. */
export interface AlarmView {
  readonly alarm: Evacuation;
  readonly answer: GetEvacuationResponse;
  /** With the ticks of this device on top. */
  readonly people: readonly EvacuationPerson[];
  /** It has not reached the school yet: nobody was told. */
  readonly local: boolean;
  /** What the page shows is what the school knows: connected, read without an error, and nothing of this device waits. */
  readonly current: boolean;
}

interface Held {
  answer: GetEvacuationResponse;
  /** When it was read, by the time the page has run. */
  ran: number;
  /** When the school said last that this alarm is there; it is no part of what an earlier answer could deny. */
  known: number;
  local: boolean;
}

/**
 * What this device knows of the alarms and does in them (REQ-CUST-SAFE-008, ADR-13): the lists that were read, and every start and tick that the school
 * does not have yet. A tick shows at once, waits in the offline vault, and goes out as soon as there is a network, once and with the time of the tap.
 * It lives as long as the page of the app, so whoever goes to another page meanwhile loses nothing, and what it holds of a running alarm outlives a page
 * that the phone drops (AlarmStore). It ends with the session: the vault says so.
 */
@Injectable({ providedIn: 'root' })
export class AlarmDesk {
  private readonly vault = inject(OfflineVault);
  private readonly store = inject(AlarmStore);
  private readonly port = signal<AlarmPort | undefined>(undefined);
  private readonly safe = signal<Safe | undefined>(undefined);
  private readonly held = signal<ReadonlyMap<string, Held>>(new Map());
  private readonly steps = signal<readonly Step[]>([]);
  /** The alarm that a start of this device became. */
  private readonly became = signal<ReadonlyMap<string, string>>(new Map());
  private readonly ready = signal<{ lists: GetEvacuationListsResponse; ran: number } | undefined>(undefined);
  /** Moves when an alarm becomes quiet. */
  private readonly moment = signal(0);
  private timer: ReturnType<typeof setTimeout> | undefined;

  /** The alarms whose last read failed. */
  private readonly behind = signal<ReadonlySet<string>>(new Set());
  /** The alarm that a page shows: its own reads say what becomes of it. */
  readonly shown = signal('');

  readonly connected = computed(() => this.port()?.connected() ?? false);
  /** How many ticks and starts the school does not have yet. */
  readonly waiting = computed(() => this.steps().filter((s) => !s.sent).length);
  /** The last tick changed nothing, because the list takes none any more. */
  readonly tooLate = signal(false);
  /** Something could not be taken: what the server said. */
  readonly refused = signal('');
  /** What this device keeps for a start without a network. */
  readonly lists = computed(() => this.ready()?.lists);

  constructor() {
    this.vault.keptBelow(SAFE, this.store.safe);
    void this.restore();
    effect(() => {
      if (this.connected() && this.waiting() > 0) untracked(() => void this.flush());
    });
    // What could not be sent or read while there is a connection is tried again, less and less often.
    effect(() => {
      const wanted = this.connected() && (this.waiting() > 0 || this.behind().size > 0);
      if (wanted) untracked(() => this.again());
      else {
        clearTimeout(this.retry);
        this.retry = undefined;
        this.tries = 0;
      }
    });
    inject(DestroyRef).onDestroy(() => clearTimeout(this.retry));
    // A call that is on its way when the network goes is waited for in vain.
    effect(() => {
      if (!this.connected()) this.cut.forEach((end) => end());
    });
    // Whatever happened at the school in the gap is on no list of before it: each has to be read again.
    effect(() => {
      if (this.connected()) return;
      untracked(() => {
        for (const [id, held] of this.held()) if (!held.local && !held.answer.evacuation!.end) this.mark(id, true);
      });
    });
    // Signed out, or the time of the lists is over: nothing of them stays. What waits goes when the vault gives it up.
    effect(() => {
      const safe = this.safe();
      if (!safe || safe.listed()) return;
      untracked(() => {
        this.held.set(new Map());
        this.ready.set(undefined);
        void this.store.dropLists();
        if (this.vault.waiting() === 0) this.steps.set([]);
      });
    });
  }

  private retry: ReturnType<typeof setTimeout> | undefined;
  private tries = 0;

  private again(): void {
    if (this.retry !== undefined) return;
    this.retry = setTimeout(
      () => {
        this.retry = undefined;
        if (!untracked(this.connected)) return;
        void this.flush();
        for (const id of untracked(this.behind)) void this.read(id).catch(() => undefined);
        if (untracked(this.waiting) > 0 || untracked(this.behind).size > 0) this.again();
      },
      AGAIN_MS[Math.min(this.tries++, AGAIN_MS.length - 1)],
    );
  }

  private readonly cut = new Set<() => void>();
  /** The answer of a call, or its loss as soon as the network goes, or when it takes too long. */
  private orCut<T>(call: Promise<T>): Promise<T> {
    let end: () => void = () => undefined;
    const late = setTimeout(() => end(), CALL_MS);
    const gone = new Promise<never>((_, reject) => (end = () => reject(new Error('the network went'))));
    this.cut.add(end);
    return Promise.race([call, gone]).finally(() => {
      clearTimeout(late);
      this.cut.delete(end);
    });
  }

  /** The signed-in area is there, or gone. */
  use(port: AlarmPort | undefined): void {
    this.port.set(port);
  }

  /** A page that opens before the red bar has its connection. */
  attach(port: AlarmPort): void {
    if (!untracked(this.port)) this.port.set(port);
  }

  private async open(lastsMs: number): Promise<Safe> {
    const safe = await this.vault.open(SAFE, lastsMs);
    this.safe.set(safe);
    return safe;
  }

  /** The alarms that run, as the school said last, and when it was asked. */
  private running: { ids: ReadonlySet<string>; asked: number } | undefined;

  /** Takes up what the page before has left: its ticks wait on, and the list stands there without a network. */
  private async restore(): Promise<void> {
    const kept = await this.store.read();
    if (kept.lists.length + kept.steps.length === 0) return;
    const safe = await this.vault.open(SAFE, kept.lists.length > 0 ? kept.leftMs : 0);
    const now = deviceNow().getTime();
    const ran = (at: number) => performance.now() - Math.max(0, now - at);
    const steps = kept.steps.map(({ id, value }) => {
      const step = decodeStep(id, value.subarray(CLOCK));
      return { ...step, ran: ran(step.at), clock: TEXT.decode(value.subarray(0, CLOCK)) };
    });
    for (const s of steps) await safe.add({ id: s.id, value: encodeStep(s) });
    this.steps.update((list) => [...steps.filter((s) => !list.some((x) => x.id === s.id)), ...list]);
    for (const { id, value } of kept.lists) {
      if (this.held().has(id)) continue;
      const at = new DataView(value.buffer, value.byteOffset).getFloat64(0);
      const local = steps.some((s) => s.kind === 'start' && s.id === id);
      this.setHeld(id, {
        answer: GetEvacuationResponse.decode(value.subarray(8)),
        ran: ran(at),
        known: ran(at),
        local,
      });
      if (!local) this.mark(id, true);
    }
    this.safe.set(safe);
    this.over();
  }

  /** The school says which alarms run, asked at the time the page had run: the list of every other one goes from the device, unless it was read since. */
  runs(ids: readonly string[], asked: number): void {
    this.running = { ids: new Set(ids), asked };
    this.over();
  }

  private over(): void {
    if (!this.running) return;
    const { ids, asked } = this.running;
    for (const [id, held] of untracked(this.held)) {
      if (held.local || held.known >= asked || held.answer.evacuation!.end || ids.has(this.idOf(id))) continue;
      // The page that shows it says how it ended; the list goes from the store all the same.
      if (this.idOf(untracked(this.shown)) !== this.idOf(id)) void this.forget(id);
      else void this.read(id).catch(() => undefined);
    }
  }

  /** The alarms that this device has a list of, the last one first. */
  readonly all = computed(() =>
    [...this.held().keys()].reverse().flatMap((id) => {
      const view = this.view(id);
      return view && !view.alarm.end ? [view] : [];
    }),
  );

  /** ran: when the list was read, by the time the page has run. */
  private keepBelow(id: string, answer: GetEvacuationResponse, ran = performance.now()): void {
    const body = GetEvacuationResponse.encode(toKeep(answer)).finish();
    const value = new Uint8Array(body.length + 8);
    new DataView(value.buffer).setFloat64(0, deviceNow().getTime() - (performance.now() - ran));
    value.set(body, 8);
    const { quiet, quietInSeconds } = answer.evacuation!;
    // The last start or tick was half an hour before it becomes quiet; of one that is quiet the list does not say how long ago it was.
    const signAt = deviceNow().getTime() - (performance.now() - ran) + quietInSeconds * 1000 - QUIET_MS;
    void this.store.putList(id, value, quiet ? undefined : signAt);
  }

  /** Keeps the lists of a site for a start without a network, until the day is over. */
  async keepLists(lists: GetEvacuationListsResponse): Promise<void> {
    void this.store.keepApp();
    const safe = await this.open(lists.leftSeconds * 1000);
    if (await safe.put('lists', GetEvacuationListsResponse.encode(lists).finish()))
      this.ready.set({ lists, ran: performance.now() });
  }

  /** The time at the school, counted on from the last answer; the clock of the device alone could be wrong. */
  private schoolClock(): string {
    const ready = this.ready();
    const last = [
      ...(ready ? [{ clock: ready.lists.clock, ran: ready.ran }] : []),
      ...[...this.held().values()].map((h) => ({ clock: h.answer.clock, ran: h.ran })),
    ]
      .filter((x) => x.clock !== '')
      .reduce<{ clock: string; ran: number } | undefined>((a, b) => (a && a.ran >= b.ran ? a : b), undefined);
    if (!last) return zurichTime(deviceNow().toISOString());
    const [h, m] = last.clock.split(':').map(Number) as [number, number];
    const at = h * 60 + m + Math.floor((performance.now() - last.ran) / 60_000);
    return `${String(Math.floor(at / 60) % 24).padStart(2, '0')}:${String(at % 60).padStart(2, '0')}`;
  }

  /** The ID under which the alarm is known now: a start of this device gets the one of the school. */
  idOf(id: string): string {
    return this.became().get(id) ?? id;
  }

  /** An alarm with what this device has done in it; undefined while nothing is known of it. */
  view(id: string): AlarmView | undefined {
    this.moment();
    const known = this.idOf(id);
    const held = this.held().get(known) ?? this.held().get(id);
    if (!held) return undefined;
    const steps = this.steps().filter((s) => this.idOf(alarmOf(s)) === known);
    const own: Own[] = steps.flatMap((s) =>
      s.kind === 'mark' ? [{ mark: s.mark, clock: s.clock || clockAt(s.at) }] : [],
    );
    const turned = steps.some((s) => s.kind === 'turn');
    const answer = held.answer;
    const quiet = performance.now() >= this.quietAt(held, steps);
    const alarm: Evacuation = {
      ...answer.evacuation!,
      kind: turned ? EvacuationKind.EVACUATION_KIND_EMERGENCY : answer.evacuation!.kind,
      quiet: !answer.evacuation!.end && quiet,
    };
    const people = alarm.end ? answer.people : withOwn(answer.people, own, answer.me, this.ready()?.lists.people ?? []);
    return {
      alarm,
      answer: { ...answer, counting: answer.counting || own.length > 0 },
      people,
      local: held.local,
      current: !held.local && this.connected() && this.waiting() === 0 && !this.behind().has(known),
    };
  }

  private quietAt(held: Held, steps: readonly Step[]): number {
    const e = held.answer.evacuation!;
    let at = e.quiet ? held.ran : held.ran + e.quietInSeconds * 1000;
    // A tick keeps it alive only while it still was.
    for (const s of steps) if ((s.ran ?? held.ran) <= at) at = Math.max(at, (s.ran ?? held.ran) + QUIET_MS);
    return at;
  }

  private setHeld(id: string, held: Held): void {
    this.held.update((m) => new Map([...m, [id, held]]));
    clearTimeout(this.timer);
    const next = Math.min(
      ...[...this.held().values()].map((h) => this.quietAt(h, [])).filter((at) => at > performance.now()),
    );
    if (Number.isFinite(next))
      this.timer = setTimeout(() => this.moment.update((n) => n + 1), next - performance.now() + 100);
  }

  private readonly reads = new Map<string, { again: boolean; run: Promise<void> }>();

  /** Reads an alarm; a second question while the first is on its way asks once more afterwards. */
  read(id: string): Promise<void> {
    const going = this.reads.get(id);
    if (going) {
      going.again = true;
      return going.run;
    }
    const mine = { again: false, run: Promise.resolve() };
    this.reads.set(id, mine);
    mine.run = (async () => {
      try {
        do {
          mine.again = false;
          const there = new Set(
            this.steps()
              .filter((s) => s.sent)
              .map((s) => s.id),
          );
          const answer = await this.orCut(this.port()!.get(this.idOf(id)));
          await this.keep(answer);
          // The answer was made after these had arrived; they go from the store only now that the list with them is in it.
          this.steps.update((list) => list.filter((s) => !there.has(s.id)));
          if (there.size > 0) void this.store.removeSteps([...there]);
          this.mark(this.idOf(id), false);
        } while (mine.again);
      } catch (error) {
        if (lost(error)) this.mark(this.idOf(id), true);
        // The school gives this alarm no more, or not to her: its list has no place here.
        else void this.forget(id);
        throw error;
      } finally {
        this.reads.delete(id);
      }
    })();
    return mine.run;
  }

  private mark(id: string, behind: boolean): void {
    if (untracked(this.behind).has(id) !== behind)
      this.behind.update((all) => new Set(behind ? [...all, id] : [...all].filter((x) => x !== id)));
  }

  private async keep(answer: GetEvacuationResponse): Promise<void> {
    const id = answer.evacuation!.id;
    if (!answer.evacuation!.end) {
      void this.store.keepApp();
      this.keepBelow(id, answer);
      const safe = await this.open(LIST_MS);
      await safe.put(`list ${id}`, GetEvacuationResponse.encode(answer).finish());
    }
    // After the end nothing of the list stays on the device; the page shows what the school says.
    else {
      void this.store.dropList(id);
      await this.safe()?.put(`list ${id}`, new Uint8Array());
    }
    this.setHeld(id, { answer, ran: performance.now(), known: performance.now(), local: false });
  }

  /**
   * Starts an alarm; the answer is the address of its page. Without a network it begins on this device, with the list of this moment that was kept, and
   * goes out by itself. undefined: there is no list to begin with.
   */
  async start(kind: EvacuationKind, siteId: string): Promise<{ id: string; emergencyRuns: boolean } | undefined> {
    const step: Step = {
      kind: 'start',
      id: crypto.randomUUID(),
      at: deviceNow().getTime(),
      ran: performance.now(),
      sent: false,
      clock: this.schoolClock(),
      request: { idempotencyKey: '', kind, siteId, agoMs: 0n },
    };
    step.request.idempotencyKey = step.id;
    if (this.connected()) {
      try {
        const got = await this.orCut(this.port()!.start({ ...step.request, agoMs: this.ago(step) }));
        return { id: got.evacuationId, emergencyRuns: got.emergencyRuns };
      } catch (error) {
        if (!lost(error)) throw error;
      }
    }
    if (!this.begin(step, siteId)) return undefined;
    await this.add(step);
    return { id: step.id, emergencyRuns: false };
  }

  /** The list of this moment, from what was kept. */
  private begin(step: Step & { kind: 'start' }, siteId: string): boolean {
    const kept = this.ready();
    const ready = kept?.lists;
    if (!ready || (ready.site?.id ?? '') !== siteId) return false;
    const clock = this.schoolClock();
    const now = ready.moments.filter((m) => m.from <= clock).at(-1) ?? ready.moments[0];
    if (!now) return false;
    const people = now.seats.map(({ person, ...seat }) => ({
      ...ready.people[person]!,
      ...seat,
      state: EvacuationState.EVACUATION_STATE_OPEN,
    }));
    const evacuation = Evacuation.fromPartial({
      id: step.id,
      kind: step.request.kind,
      site: ready.site,
      day: ready.day,
      since: clock,
      startedBy: ready.me,
      // Counted from when the list was read, like everything of a list.
      quietInSeconds: Math.ceil((performance.now() - kept.ran + QUIET_MS) / 1000),
      lastSign: clock,
      mine: true,
    });
    const answer = GetEvacuationResponse.fromPartial({
      evacuation,
      people,
      unknown: now.unknown,
      school: true,
      noNumbers: ready.noNumbers,
      askName: ready.askName,
      me: ready.me,
      clock: ready.clock,
    });
    this.setHeld(step.id, { answer, ran: kept.ran, known: kept.ran, local: true });
    this.keepBelow(step.id, answer, kept.ran);
    return true;
  }

  /** Ticks a person, or takes back what is said about her: a tick replaces those that this device shows. */
  async tick(
    id: string,
    personId: string,
    state: EvacuationState,
    visitor?: { first: string; last: string },
  ): Promise<void> {
    this.tooLate.set(false);
    this.refused.set('');
    const seen = this.view(id)?.people.find((p) => p.id === personId)?.ticks ?? [];
    const mark = EvacuationMark.fromPartial({
      id: crypto.randomUUID(),
      personId,
      state,
      replaces: seen.map((t) => t.id),
      firstName: visitor?.first ?? '',
      lastName: visitor?.last ?? '',
    });
    await this.add({
      kind: 'mark',
      id: mark.id,
      alarm: this.idOf(id),
      mark,
      at: deviceNow().getTime(),
      ran: performance.now(),
      clock: this.schoolClock(),
      sent: false,
    });
  }

  /** *Es ist ein Ernstfall*: the ticks stay. */
  async turn(id: string): Promise<void> {
    this.refused.set('');
    const key = crypto.randomUUID();
    await this.add({
      kind: 'turn',
      id: key,
      request: { idempotencyKey: key, evacuationId: this.idOf(id), agoMs: 0n },
      at: deviceNow().getTime(),
      ran: performance.now(),
      clock: this.schoolClock(),
      sent: false,
    });
  }

  /**
   * A start of this device has reached the school: its list and what waits in it go on under the ID of the alarm there, until the list of the school comes.
   * Nothing is left under the old one, so the end finds everything.
   */
  private arrived(id: string, alarm: string): void {
    this.became.update((m) => new Map([...m, [id, alarm]]));
    const held = this.held().get(id);
    if (held) {
      const { answer, ran } = held;
      this.held.update((m) => new Map([...m].filter(([k]) => k !== id)));
      if (!this.held().has(alarm)) {
        const theirs = { ...answer, evacuation: { ...answer.evacuation!, id: alarm } };
        this.setHeld(alarm, { answer: theirs, ran, known: performance.now(), local: false });
        this.keepBelow(alarm, theirs, ran);
      }
      this.mark(alarm, true);
      void this.store.dropList(id);
    }
    const under = (s: Step): Step =>
      s.kind === 'mark' && s.alarm === id
        ? { ...s, alarm }
        : s.kind === 'turn' && s.request.evacuationId === id
          ? { ...s, request: { ...s.request, evacuationId: alarm } }
          : s;
    this.steps.update((list) => list.map(under));
    for (const s of this.steps()) if (s.kind !== 'start' && !s.sent && alarmOf(s) === alarm) this.keepStep(s);
  }

  private keepStep(step: Step): void {
    const kept = step.kind === 'mark' ? { ...step, mark: markToKeep(step.mark) } : step;
    const body = encodeStep(kept);
    const value = new Uint8Array(body.length + CLOCK);
    value.set(new TextEncoder().encode(step.clock));
    value.set(body, CLOCK);
    void this.store.addStep(step.id, value);
  }

  private async add(step: Step): Promise<void> {
    this.steps.update((list) => [...list, step]);
    this.keepStep(step);
    const safe = this.safe() ?? (await this.open(LIST_MS));
    await safe.add({ id: step.id, value: encodeStep(step) });
  }

  /** How long ago a step was tapped: by the time the page has run or by the clock of the device, whichever says more, because a device that slept may count less. */
  private ago(s: Step): bigint {
    const byClock = deviceNow().getTime() - s.at;
    const byPage = s.ran === undefined ? 0 : performance.now() - s.ran;
    return BigInt(Math.round(Math.max(byClock, byPage, 0)));
  }

  private flushing = false;

  /** Sends what waits, in the order in which it was done. */
  private async flush(): Promise<void> {
    if (this.flushing) return;
    this.flushing = true;
    const touched = new Set<string>();
    try {
      for (;;) {
        const port = this.port();
        const next = this.steps().find((s) => !s.sent);
        if (!port || !next || !untracked(this.connected)) break;
        const group =
          next.kind === 'mark'
            ? this.steps()
                .filter((s): s is Step & { kind: 'mark' } => !s.sent && s.kind === 'mark' && s.alarm === next.alarm)
                .slice(0, BATCH)
            : [next];
        let gone: readonly Step[] = [];
        try {
          gone = await this.orCut(this.send(port, next, group));
        } catch (error) {
          if (lost(error)) break;
          // Whatever the server does not take it never will: one of several is found by sending each alone.
          if (group.length > 1) {
            try {
              gone = await this.sendEach(port, group as (Step & { kind: 'mark' })[]);
            } catch {
              break; // the network went meanwhile: all of them are sent again
            }
          } else {
            this.refused.set(error instanceof GrpcError ? error.message : 'internal');
            gone = group;
          }
        }
        const ids = group.map((s) => s.id);
        await this.safe()?.remove(ids);
        if (gone.length > 0) void this.store.removeSteps(gone.map((s) => s.id));
        this.steps.update((list) =>
          list.filter((s) => !gone.includes(s)).map((s) => (ids.includes(s.id) ? { ...s, sent: true } : s)),
        );
        touched.add(alarmOf(next));
      }
    } finally {
      this.flushing = false;
    }
    for (const id of touched)
      void this.read(id).catch((error: unknown) => console.warn('the alarm did not load', error));
  }

  /** Sends one step, or ticks together; the answer are those that count for nothing. */
  private async send(port: AlarmPort, next: Step, group: readonly Step[]): Promise<readonly Step[]> {
    if (next.kind === 'start') {
      const got = await port.start({ ...next.request, agoMs: this.ago(next) });
      this.arrived(next.id, got.evacuationId);
      return [];
    }
    if (next.kind === 'turn') {
      const request = { ...next.request, evacuationId: this.idOf(next.request.evacuationId), agoMs: this.ago(next) };
      await port.turn(request);
      return [];
    }
    const marks = group.flatMap((s) => (s.kind === 'mark' ? [{ ...s.mark, agoMs: this.ago(s) }] : []));
    const { tooLate } = await port.mark({ evacuationId: this.idOf(next.alarm), marks });
    if (tooLate.length > 0) this.tooLate.set(true);
    return group.filter((s) => tooLate.includes(s.id));
  }

  private async sendEach(port: AlarmPort, group: readonly (Step & { kind: 'mark' })[]): Promise<readonly Step[]> {
    const gone: Step[] = [];
    for (const s of group) {
      try {
        gone.push(...(await this.send(port, s, [s])));
      } catch (error) {
        if (lost(error)) throw error;
        this.refused.set(error instanceof GrpcError ? error.message : 'internal');
        gone.push(s);
      }
    }
    return gone;
  }

  /** The alarm is over: nothing of its list stays on the device. */
  async forget(id: string): Promise<void> {
    const known = this.idOf(id);
    this.held.update((m) => new Map([...m].filter(([k]) => k !== known && k !== id)));
    for (const k of new Set([known, id])) void this.store.dropList(k);
    this.mark(known, false);
    const safe = this.safe();
    await safe?.put(`list ${known}`, new Uint8Array());
  }
}

const alarmOf = (s: Step): string => (s.kind === 'mark' ? s.alarm : s.kind === 'turn' ? s.request.evacuationId : s.id);
const clockAt = (at: number): string => zurichTime(new Date(at).toISOString());

/** The answer never came; whatever was asked may or may not have arrived, and is sent again. */
function lost(error: unknown): boolean {
  return (
    !(error instanceof GrpcError) ||
    [
      GrpcStatus.UNAVAILABLE,
      GrpcStatus.DEADLINE_EXCEEDED,
      GrpcStatus.CANCELLED,
      GrpcStatus.UNAUTHENTICATED,
      GrpcStatus.INTERNAL,
      GrpcStatus.UNKNOWN,
      GrpcStatus.RESOURCE_EXHAUSTED,
    ].includes(error.code)
  );
}
