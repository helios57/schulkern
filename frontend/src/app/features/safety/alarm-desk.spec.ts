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
import { AlarmDesk, AlarmPort, Step, decodeStep, encodeStep } from './alarm-desk';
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

  function setUp() {
    TestBed.configureTestingModule({ providers: [{ provide: PageOwner, useValue: { account: 'lukas' } }] });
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

  beforeEach(() => vi.useFakeTimers({ now: new Date('2027-01-12T13:00:00Z') }));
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
});
