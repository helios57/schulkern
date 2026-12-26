import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { GrpcError, GrpcStatus } from 'nggorpc';
import {
  MarkRollCallRequest,
  MarkRollCallResponse,
  RollCallEntry,
  RollCallState,
} from '../../../gen/schulkern/safety/v1/roll_call';
import { PageOwner } from '../../core/page-owner';
import { RollDesk, RollStep, withSteps } from './roll-desk';

const { ROLL_CALL_STATE_OPEN: OPEN, ROLL_CALL_STATE_HERE: HERE, ROLL_CALL_STATE_MISSING: MISSING } = RollCallState;
const day = { year: 2027, month: 1, day: 11 };
const tick = (studentId: string, state = HERE, replaces: string[] = []) => ({
  studentId,
  state,
  arrived: '',
  lastSeen: '',
  replaces,
  decides: false,
});

describe('the ticks of a device on top of the list of the school', () => {
  const step = (id: string, state: RollCallState, replaces: string[] = []): RollStep => ({
    id,
    day,
    part: 1,
    name: 'Leo K.',
    at: Date.parse('2027-01-11T08:10:00+01:00'),
    sent: false,
    mark: { ...tick('leo', state, replaces), id, agoMs: 0n },
  });
  const leo = (more: Partial<RollCallEntry> = {}) =>
    RollCallEntry.fromPartial({ studentId: 'leo', name: 'Leo K.', state: OPEN, ...more });

  it('say who is there and since when, until the list holds them', () => {
    const ticked = withSteps(leo(), [step('a', HERE)], 'Lukas Meier');
    expect(ticked).toMatchObject({ state: HERE, by: 'Lukas Meier', clock: '08:10', marks: ['a'] });
    const back = withSteps(leo(), [step('a', HERE), step('b', OPEN, ['a'])], 'Lukas Meier');
    expect(back).toMatchObject({ state: OPEN, by: '', marks: ['b'] });
    const known = leo({ state: MISSING, marks: ['a', 'c'], by: 'Petra Lang' });
    expect(withSteps(known, [step('a', HERE)], 'Lukas Meier')).toBe(known);
    // Nor is one of his that came before it said again.
    expect(withSteps(known, [step('0', OPEN), step('a', HERE, ['0'])], 'Lukas Meier')).toBe(known);
  });

  it('hold when they are the last word, and not against what somebody else has said since', () => {
    const ruth = (clock: string) => leo({ state: HERE, by: 'Ruth Ammann', clock, marks: ['r'] });
    expect(withSteps(ruth('08:12'), [step('b', MISSING)], 'Lukas Meier')).toMatchObject({ state: HERE, marks: ['r'] });
    const last = withSteps(ruth('08:09'), [step('b', MISSING)], 'Lukas Meier');
    expect(last).toMatchObject({ state: MISSING, by: 'Lukas Meier', marks: ['r', 'b'] });
  });
});

describe('RollDesk', () => {
  const connected = signal(true);
  let sent: MarkRollCallRequest[] = [];
  let answer: (r: MarkRollCallRequest) => Promise<MarkRollCallResponse>;
  const settle = async () => {
    for (let i = 0; i < 12; i++) {
      TestBed.tick();
      await Promise.resolve();
    }
  };
  beforeEach(() => {
    connected.set(true);
    sent = [];
    answer = () => Promise.resolve({ notTaken: [] });
    TestBed.configureTestingModule({ providers: [{ provide: PageOwner, useValue: { account: 'lukas' } }] });
    TestBed.inject(RollDesk).use({ connected, mark: (r) => (sent.push(r), answer(r)) });
  });

  it('keeps what was ticked without a network and sends it once, in its order', async () => {
    const desk = TestBed.inject(RollDesk);
    connected.set(false);
    await desk.add(day, 1, tick('leo'), 'leo');
    await desk.add(day, 1, tick('mael', MISSING), 'mael');
    await settle();
    expect([sent.length, desk.waiting(), desk.alarmWaits()]).toEqual([0, 2, true]);
    expect(desk.of(day, 3)).toEqual([]);
    connected.set(true);
    await settle();
    expect(sent.map((r) => r.marks.map((m) => m.studentId))).toEqual([['leo', 'mael']]);
    expect([desk.waiting(), desk.alarmWaits()]).toEqual([0, false]);
    // The list that was asked for afterwards holds them.
    const known = desk.sentNow();
    expect(known.size).toBe(2);
    desk.settle(known);
    expect(desk.of(day, 1)).toEqual([]);
  });

  it('loses no tick with one that is not taken: the school names it, or refuses the call and gets them one by one', async () => {
    const desk = TestBed.inject(RollDesk);
    connected.set(false);
    for (const id of ['leo', 'mael', 'tim']) await desk.add(day, 1, tick(id), id);
    answer = (r) =>
      Promise.resolve({
        notTaken: r.marks
          .filter((m) => m.studentId === 'mael')
          .map((m) => ({ id: m.id, studentId: 'mael', reason: 'student' })),
      });
    connected.set(true);
    await settle();
    expect([sent.length, desk.waiting(), desk.refused(), desk.sentNow().size]).toEqual([1, 0, ['mael'], 2]);

    // What was not taken is unknown to the school: the next tick does not name it.
    connected.set(false);
    await desk.add(day, 3, tick('mael'), 'mael');
    const old = desk.of(day, 3)[0]!.id;
    await desk.add(day, 3, tick('mael', OPEN, [old]), 'mael');
    let first = true;
    answer = (r) => {
      const notTaken = first ? [{ id: r.marks[0]!.id, studentId: 'mael', reason: 'student' }] : [];
      first = false;
      return Promise.resolve({ notTaken });
    };
    connected.set(true);
    await settle();
    expect(desk.of(day, 3).map((s) => s.mark.replaces)).toEqual([[]]);
    desk.settle(desk.sentNow());
    sent = [{ day, part: 1, marks: [] }];

    connected.set(false);
    for (const id of ['lea', 'ben', 'mia']) await desk.add(day, 1, tick(id), id);
    answer = (r) =>
      r.marks.some((m) => m.studentId === 'ben')
        ? Promise.reject(new GrpcError(GrpcStatus.PERMISSION_DENIED, 'student'))
        : Promise.resolve({ notTaken: [] });
    connected.set(true);
    await settle();
    await settle();
    expect(sent.slice(1).map((r) => r.marks.map((m) => m.studentId))).toEqual([
      ['lea', 'ben', 'mia'],
      ['lea'],
      ['ben'],
      ['mia'],
    ]);
    expect([desk.waiting(), desk.refused(), desk.sentNow().size]).toEqual([0, ['ben'], 2]);
  });

  it('goes on after a lost answer with the same tick, and says when the school did not take one', async () => {
    vi.useFakeTimers();
    try {
      const desk = TestBed.inject(RollDesk);
      answer = () => Promise.reject(new GrpcError(GrpcStatus.UNAVAILABLE, 'gone'));
      await desk.add(day, 1, tick('leo'), 'leo');
      await settle();
      expect([sent.length, desk.waiting()]).toEqual([1, 1]);
      answer = () => Promise.reject(new GrpcError(GrpcStatus.PERMISSION_DENIED, 'roll_call'));
      await vi.advanceTimersByTimeAsync(1000);
      await settle();
      expect(sent[1]!.marks[0]!.id).toBe(sent[0]!.marks[0]!.id);
      expect([desk.waiting(), desk.refused()]).toEqual([0, ['leo']]);
      expect(desk.of(day, 1)).toEqual([]);
    } finally {
      vi.useRealTimers();
    }
  });
});
