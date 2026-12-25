import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { GrpcError, GrpcStatus } from 'nggorpc';
import {
  EvacuationGroup,
  EvacuationKind,
  EvacuationState,
  GetEvacuationListsResponse,
  GetEvacuationResponse,
  MarkEvacuationRequest,
  StartEvacuationRequest,
  TurnIntoEmergencyRequest,
} from '../../../gen/schulkern/safety/v1/evacuation';
import { PageOwner } from '../../core/page-owner';
import { SessionEnd } from '../../core/session-end';
import { AlarmDesk, AlarmPort, LIST_MS, Step, decodeStep, encodeStep } from './alarm-desk';
import { AlarmStore } from './alarm-store';
import { missing } from './stand';

const THERE = EvacuationState.EVACUATION_STATE_PRESENT;
const OPEN = EvacuationState.EVACUATION_STATE_OPEN;
const DRILL = EvacuationKind.EVACUATION_KIND_DRILL;

describe('AlarmDesk', () => {
  const answer = (id: string, there: readonly string[] = [], more = {}) =>
    GetEvacuationResponse.fromPartial({
      me: 'Lukas Meier',
      evacuation: { id, kind: DRILL, since: '14:00', quietInSeconds: 1800, ...more },
      people: ['mia', 'kevin'].map((name) => ({
        id: name,
        name,
        group: EvacuationGroup.EVACUATION_GROUP_EXPECTED,
        state: there.includes(name) ? THERE : OPEN,
        ticks: there.includes(name) ? [{ id: `t-${name}`, state: THERE, by: 'Petra Lang', clock: '14:01' }] : [],
      })),
    });

  const below = {
    lists: new Map<string, Uint8Array>(),
    steps: new Map<string, Uint8Array>(),
    leftMs: 0,
    signs: [] as (number | undefined)[],
  };
  const entries = (m: ReadonlyMap<string, Uint8Array>) => [...m].map(([id, value]) => ({ id, value }));

  function setUp() {
    // What the browser keeps below the vault: here a page's memory, which a second desk finds again (alarm-store.spec.ts reads the real one).
    const store = {
      safe: () => true,
      read: () => Promise.resolve({ lists: entries(below.lists), steps: entries(below.steps), leftMs: below.leftMs }),
      putList: async (id: string, value: Uint8Array, signAt: number | undefined) => {
        below.lists.set(id, value);
        below.signs.push(signAt);
      },
      addStep: async (id: string, value: Uint8Array) => void below.steps.set(id, value),
      removeSteps: async (ids: readonly string[]) => ids.forEach((id) => below.steps.delete(id)),
      dropList: async (id: string) => void below.lists.delete(id),
      dropLists: async () => below.lists.clear(),
      keepApp: () => Promise.resolve(),
    };
    TestBed.configureTestingModule({
      providers: [
        { provide: PageOwner, useValue: { account: 'lukas' } },
        { provide: AlarmStore, useValue: store },
      ],
    });
    const connected = signal(true);
    const sent: { start: StartEvacuationRequest[]; turn: TurnIntoEmergencyRequest[]; mark: MarkEvacuationRequest[] } = {
      start: [],
      turn: [],
      mark: [],
    };
    const port: AlarmPort & { answer: GetEvacuationResponse; loss: unknown; late: string[] } = {
      connected,
      answer: answer('a'),
      loss: undefined,
      late: [],
      get: () => Promise.resolve(port.answer),
      start: async (r) => {
        if (port.loss) throw port.loss;
        sent.start.push(r);
        return { evacuationId: 'a', joined: false, emergencyRuns: false };
      },
      turn: async (r) => {
        if (port.loss) throw port.loss;
        sent.turn.push(r);
      },
      mark: async (r) => {
        if (port.loss) throw port.loss;
        sent.mark.push(r);
        return { tooLate: r.marks.map((m) => m.id).filter(() => port.late.length > 0) };
      },
    };
    const desk = TestBed.inject(AlarmDesk);
    desk.use(port);
    return { desk, port, connected, sent, session: TestBed.inject(SessionEnd) };
  }
  const settle = async () => {
    for (let i = 0; i < 30; i++) {
      TestBed.tick();
      await Promise.resolve();
    }
  };
  const open = (desk: AlarmDesk, id = 'a') =>
    desk
      .view(id)!
      .people.filter(missing)
      .map((p) => p.id);

  beforeEach(() => {
    below.lists.clear();
    below.steps.clear();
    below.leftMs = LIST_MS;
    below.signs = [];
    vi.useFakeTimers({ now: new Date('2027-01-12T13:00:00Z') });
  });
  afterEach(() => vi.useRealTimers());

  it('shows a tick at once and sends it, with what this device had seen', async () => {
    const { desk, port, sent } = setUp();
    port.answer = answer('a', ['kevin']);
    await desk.read('a');
    const mine = desk.tick('a', 'mia', THERE);
    expect(open(desk)).toEqual([]);
    await mine;
    port.answer = answer('a', ['mia', 'kevin']);
    await settle();
    expect(sent.mark).toHaveLength(1);
    expect(sent.mark[0]).toMatchObject({
      evacuationId: 'a',
      marks: [{ personId: 'mia', state: THERE, replaces: [], agoMs: 0n }],
    });
    await desk.tick('a', 'kevin', OPEN);
    await settle();
    expect(sent.mark[1]!.marks[0]!.replaces).toEqual(['t-kevin']);
    expect(desk.waiting()).toBe(0);
  });

  it('keeps the ticks without a network and sends them once, with how long ago each was tapped', async () => {
    const { desk, port, connected, sent } = setUp();
    await desk.read('a');
    connected.set(false);
    await settle();
    await desk.tick('a', 'mia', THERE);
    vi.advanceTimersByTime(60_000);
    await desk.tick('a', 'kevin', THERE);
    await settle();
    expect(sent.mark).toEqual([]);
    expect([desk.waiting(), open(desk)]).toEqual([2, []]);
    vi.advanceTimersByTime(30_000);
    port.answer = answer('a', ['mia', 'kevin']);
    connected.set(true);
    await settle();
    expect(sent.mark.flatMap((r) => r.marks.map((m) => [m.personId, m.agoMs]))).toEqual([
      ['mia', 90_000n],
      ['kevin', 30_000n],
    ]);
    expect(desk.waiting()).toBe(0);
    connected.set(false);
    connected.set(true);
    await settle();
    expect(sent.mark).toHaveLength(1);
  });

  it('starts without a network with the list of the moment, and the ticks name the start', async () => {
    const { desk, port, connected, sent } = setUp();
    await desk.keepLists(
      GetEvacuationListsResponse.fromPartial({
        site: { id: 'l', name: 'Lernwil' },
        clock: '13:25',
        leftSeconds: 3600,
        me: 'Lukas Meier',
        people: [
          { id: 'mia', name: 'Mia R.' },
          { id: 'dario', name: 'Dario Z.' },
        ],
        moments: [
          { from: '13:25', seats: [{ person: 1, group: EvacuationGroup.EVACUATION_GROUP_EXPECTED }] },
          {
            from: '13:30',
            seats: [
              { person: 0, group: EvacuationGroup.EVACUATION_GROUP_EXPECTED },
              { person: 1, group: EvacuationGroup.EVACUATION_GROUP_JUST_LEFT },
            ],
          },
        ],
      }),
    );
    connected.set(false);
    await settle();
    vi.advanceTimersByTime(6 * 60_000);
    expect(await desk.start(DRILL, 'another')).toBeUndefined();
    const got = await desk.start(DRILL, 'l');
    const { id } = got!;
    expect(desk.view(id)).toMatchObject({ local: true, alarm: { since: '13:31', site: { name: 'Lernwil' } } });
    expect(open(desk, id)).toEqual(['mia']);
    await desk.tick(id, 'mia', THERE);
    expect(desk.waiting()).toBe(2);
    vi.advanceTimersByTime(60_000);
    port.answer = answer('a', ['mia']);
    connected.set(true);
    await settle();
    expect(sent.start).toMatchObject([{ idempotencyKey: id, siteId: 'l', agoMs: 60_000n }]);
    expect(sent.mark[0]).toMatchObject({ evacuationId: 'a', marks: [{ personId: 'mia' }] });
    expect(desk.idOf(id)).toBe('a');
    expect(desk.view(id)).toMatchObject({ local: false, alarm: { id: 'a' } });
  });

  it('tries again after a loss, and gives up what the server refuses with the reason', async () => {
    const { desk, port, connected, sent } = setUp();
    await desk.read('a');
    port.loss = new GrpcError(GrpcStatus.UNAVAILABLE, 'gone');
    await desk.tick('a', 'mia', THERE);
    await settle();
    expect(desk.waiting()).toBe(1);
    port.loss = undefined;
    connected.set(false);
    await settle();
    connected.set(true);
    await settle();
    expect([sent.mark.length, desk.waiting()]).toEqual([1, 0]);
    port.loss = new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'not_counting');
    await desk.turn('a');
    await settle();
    expect([desk.waiting(), desk.refused()]).toEqual([0, 'not_counting']);
    expect(desk.view('a')!.alarm.kind).toBe(DRILL);
    port.loss = undefined;
    port.late = ['all'];
    await desk.tick('a', 'kevin', THERE);
    await settle();
    expect([desk.tooLate(), open(desk)]).toEqual([true, ['mia', 'kevin']]);
  });

  it('says by itself when half an hour is over, and a tick moves that', async () => {
    const { desk, connected } = setUp();
    await desk.read('a');
    connected.set(false);
    vi.advanceTimersByTime(29 * 60_000);
    expect(desk.view('a')!.alarm.quiet).toBe(false);
    await desk.tick('a', 'mia', THERE);
    vi.advanceTimersByTime(2 * 60_000);
    expect(desk.view('a')!.alarm.quiet).toBe(false);
    vi.advanceTimersByTime(30 * 60_000);
    expect(desk.view('a')!.alarm.quiet).toBe(true);
  });

  it('holds nothing any more when she has signed out', async () => {
    const { desk, connected, session } = setUp();
    await desk.read('a');
    connected.set(false);
    await desk.tick('a', 'mia', THERE);
    await session.end('left');
    await settle();
    expect(desk.view('a')).toBeUndefined();
    expect(desk.waiting()).toBe(0);
  });

  it('reads back what it wrote for a page that comes after it', () => {
    const rest = { at: 1_800_000_000_000, ran: undefined, clock: '', sent: false };
    const steps: Step[] = [
      { ...rest, id: 's', kind: 'start', request: { idempotencyKey: 's', kind: DRILL, siteId: 'l', agoMs: 0n } },
      { ...rest, id: 't', kind: 'turn', request: { idempotencyKey: 't', evacuationId: 'a', agoMs: 0n } },
      {
        ...rest,
        id: 'm',
        kind: 'mark',
        alarm: 'a',
        mark: { id: 'm', personId: 'mia', state: THERE, replaces: ['x'], agoMs: 0n, firstName: '', lastName: '' },
      },
    ];
    for (const s of steps) {
      const got = decodeStep(s.id, encodeStep(s));
      expect(encodeStep(got)).toEqual(encodeStep(s));
      expect([got.kind, got.at]).toEqual([s.kind, s.at]);
    }
  });

  it('takes up what the page before has left, sends it with the time of each tap, and drops a list whose alarm has ended', async () => {
    const before = setUp();
    before.port.answer = answer('a', ['kevin']);
    await before.desk.read('a');
    before.connected.set(false);
    before.desk.use(undefined);
    await before.desk.tick('a', 'mia', THERE);
    expect(below.steps.size).toBe(1);
    TestBed.resetTestingModule();
    vi.advanceTimersByTime(4 * 60_000);

    // The phone has dropped the page: the next one has the list and the tick, still without a network.
    const after = setUp();
    after.connected.set(false);
    await settle();
    expect(after.desk.all().map((v) => v.alarm.id)).toEqual(['a']);
    expect(open(after.desk)).toEqual([]);
    expect(after.desk.waiting()).toBe(1);
    after.port.answer = answer('a', ['kevin', 'mia']);
    after.connected.set(true);
    await settle();
    expect(after.sent.mark.map((r) => r.marks.map((m) => [m.personId, m.agoMs]))).toEqual([[['mia', 240_000n]]]);
    expect([below.steps.size, below.lists.size]).toEqual([0, 1]);

    // Without a word from this page the alarm ends: the next one learns it from the school.
    TestBed.resetTestingModule();
    const last = setUp();
    last.port.get = () => new Promise(() => undefined);
    await settle();
    last.desk.runs(['b', 'a'], performance.now() + 1);
    expect(last.desk.all()).toHaveLength(1);
    last.desk.runs(['b'], performance.now() + 1);
    await settle();
    expect(last.desk.all()).toHaveLength(0);
    expect(below.lists.size).toBe(0);
  });

  it('says to the store when the last tick was, not when it read the list, and takes the time up that is left', async () => {
    const { desk, port } = setUp();
    port.answer.evacuation!.quietInSeconds = 10 * 60;
    await desk.read('a');
    vi.advanceTimersByTime(11 * 60_000);
    port.answer = answer('a');
    Object.assign(port.answer.evacuation!, { quiet: true, quietInSeconds: 0 });
    await desk.read('a');
    expect(below.signs).toEqual([new Date('2027-01-12T12:40:00Z').getTime(), undefined]);

    TestBed.resetTestingModule();
    below.leftMs = 60_000;
    const next = setUp();
    next.connected.set(false);
    await settle();
    expect(next.desk.all()).toHaveLength(1);
    vi.advanceTimersByTime(61_000);
    await settle();
    expect(next.desk.all()).toHaveLength(0);
  });

  it('sends again what was lost while there is a connection, also when a call says nothing', async () => {
    const { desk, port, sent } = setUp();
    await desk.read('a');
    port.loss = new GrpcError(GrpcStatus.UNAVAILABLE, 'gone');
    await desk.tick('a', 'mia', THERE);
    await settle();
    expect([desk.waiting(), desk.view('a')!.current]).toEqual([1, false]);
    port.loss = undefined;
    vi.advanceTimersByTime(1000);
    await settle();
    expect([sent.mark.length, desk.waiting()]).toEqual([1, 0]);

    // The next one never gets an answer: it is given up after ten seconds and made again.
    const { mark } = port;
    port.mark = () => new Promise(() => undefined);
    await desk.tick('a', 'kevin', THERE);
    await settle();
    port.mark = mark;
    vi.advanceTimersByTime(9000);
    await settle();
    expect(desk.waiting()).toBe(1);
    vi.advanceTimersByTime(1000);
    await settle();
    vi.advanceTimersByTime(5000);
    await settle();
    expect([sent.mark.length, desk.waiting()]).toEqual([2, 0]);
  });

  it('takes a list for one of now only after it was read, and reads it again by itself', async () => {
    const { desk, port } = setUp();
    await desk.read('a');
    expect(desk.view('a')!.current).toBe(true);
    const { get } = port;
    port.get = () => Promise.reject(new GrpcError(GrpcStatus.UNAVAILABLE, 'gone'));
    await expect(desk.read('a')).rejects.toThrow();
    await settle();
    expect(desk.view('a')!.current).toBe(false);
    port.get = get;
    vi.advanceTimersByTime(1000);
    await settle();
    expect(desk.view('a')!.current).toBe(true);
  });

  it('keeps a tick that was sent until the list with it is on the device', async () => {
    const { desk, port, sent } = setUp();
    await desk.read('a');
    let give: (a: GetEvacuationResponse) => void = () => undefined;
    port.get = () => new Promise((resolve) => (give = resolve));
    await desk.tick('a', 'mia', THERE);
    await settle();
    expect([sent.mark.length, desk.waiting(), below.steps.size]).toEqual([1, 0, 1]);
    give(answer('a', ['mia']));
    await settle();
    expect(below.steps.size).toBe(0);
  });

  it('drops the list of an alarm that has ended while another page was open, but none that was read since', async () => {
    const { desk } = setUp();
    const asked = performance.now();
    vi.advanceTimersByTime(10);
    await desk.read('a');
    desk.runs([], asked);
    expect(desk.all()).toHaveLength(1);
    vi.advanceTimersByTime(10);
    desk.runs([], performance.now());
    await settle();
    expect([desk.all().length, below.lists.size]).toEqual([0, 0]);
  });

  const kept = () =>
    GetEvacuationListsResponse.fromPartial({
      clock: '14:00',
      leftSeconds: 3600,
      me: 'Lukas Meier',
      people: [{ id: 'mia', name: 'mia' }],
      moments: [{ from: '13:00', seats: [{ person: 0, group: EvacuationGroup.EVACUATION_GROUP_EXPECTED }] }],
    });

  it('goes on under the alarm of the school once its own start has arrived, and forgets it with the end', async () => {
    const { desk, port, connected, sent } = setUp();
    await desk.keepLists(kept());
    vi.advanceTimersByTime(120_000);
    connected.set(false);
    const { id } = (await desk.start(DRILL, ''))!;
    expect(desk.view(id)!.answer.clock).toBe('14:00');
    expect(desk.view(id)!.alarm.since).toBe('14:02');
    await desk.tick(id, 'mia', THERE);
    // The start arrives, and the list of the school does not come yet: his own goes on, and the running alarms were asked for before.
    port.get = () => new Promise(() => undefined);
    connected.set(true);
    const asked = performance.now();
    await settle();
    expect([sent.start.length, sent.mark.length]).toEqual([1, 1]);
    desk.runs([], asked);
    expect(desk.all().map((v) => [v.alarm.id, v.local, v.current])).toEqual([['a', false, false]]);
    expect(open(desk, 'a')).toEqual([]);
    expect([...below.lists.keys()]).toEqual(['a']);
    // The network goes again: ticking goes on under the same alarm, also after a reload.
    connected.set(false);
    await desk.tick('a', 'mia', OPEN);
    expect(open(desk, 'a')).toEqual(['mia']);
    await desk.forget('a');
    expect([desk.all().length, below.lists.size]).toEqual([0, 0]);
  });

  it('takes no list from before a gap in the connection for one of now', async () => {
    const { desk, port, connected } = setUp();
    await desk.read('a');
    connected.set(false);
    await settle();
    await desk.tick('a', 'mia', THERE);
    port.get = () => new Promise(() => undefined);
    connected.set(true);
    await settle();
    expect([desk.waiting(), desk.view('a')!.current]).toEqual([0, false]);
  });

  it('drops the list of an alarm that the school does not give any more', async () => {
    const { desk, port } = setUp();
    await desk.read('a');
    port.get = () => Promise.reject(new GrpcError(GrpcStatus.NOT_FOUND, 'evacuation'));
    await expect(desk.read('a')).rejects.toThrow();
    await settle();
    expect(desk.all()).toHaveLength(0);
  });
});
