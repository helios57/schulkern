import { ModuleKind } from '../../../../gen/schulkern/epochs/v1/modules';
import { Offering } from '../../../../gen/schulkern/epochs/v1/offerings';
import { Enrolment, EnrolmentStatus, GetWeekGridResponse, Plan } from '../../../../gen/schulkern/epochs/v1/plans';
import { SelfModule, SelfModuleState } from '../../../../gen/schulkern/epochs/v1/self_modules';
import { PlanModel } from './plan';
import { Attempt, NO_WINDOW, approved, selfWindows, stateKey, windowKey, windowOf } from './self-module';

// The self module in the plan (slice 2D.1; UJ-02.S3, UJ-15.S21): the windows the form offers, what an approved
// self module holds and counts, and the words of its states.

const hour = (h: number) => `${String(h).padStart(2, '0')}:00`;
const window = (weekday: number, position: number, fixed = false) => ({
  weekday,
  position,
  startsAt: hour(8 + position),
  endsAt: hour(9 + position),
  fixed,
  label: fixed ? 'Coaching' : '',
});

const grid = GetWeekGridResponse.fromPartial({
  windows: [window(1, 1), window(1, 2, true), window(4, 1), window(4, 2), window(4, 3)],
  offerings: [
    Offering.fromPartial({
      id: 'film',
      moduleTitle: 'Film',
      moduleKind: ModuleKind.MODULE_KIND_GUIDED,
      fields: { weekday: 4, firstWindow: 1, lastWindow: 1 },
    }),
  ],
});

const self = (id: string, state: SelfModuleState, weekday: number, window: number, tenths = 20) =>
  SelfModule.fromPartial({
    id,
    state,
    ...(weekday ? { startsAt: hour(8 + window), endsAt: hour(9 + window) } : {}),
    fields: { title: id, workloadTenths: tenths, weekday, window },
  });

const model = (selfModules: SelfModule[], enrolments: Enrolment[] = []) =>
  new PlanModel(grid, Plan.fromPartial({ enrolments, selfModules }));

describe('self module window', () => {
  it('keeps a window as "weekday-window" and reads it back', () => {
    expect(windowKey(4, 3)).toBe('4-3');
    expect(windowKey(0, 0)).toBe(NO_WINDOW);
    expect(windowOf('4-3')).toEqual({ weekday: 4, window: 3 });
    expect(windowOf(NO_WINDOW)).toEqual({ weekday: 0, window: 0 });
  });

  it('offers only the free windows, never a fixed block (UJ-15.S21)', () => {
    expect(selfWindows(model([])).map((w) => w.key)).toEqual(['1-1', '4-1', '4-2', '4-3']);
    const held = model(
      [self('kurz', SelfModuleState.SELF_MODULE_STATE_APPROVED, 4, 3)],
      [
        Enrolment.fromPartial({
          id: 'e',
          offeringId: 'film',
          status: EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED,
        }),
      ],
    );
    // Thursday W1 holds the film, W3 the approved self module.
    expect(selfWindows(held).map((w) => w.key)).toEqual(['1-1', '4-2']);
    // A revision keeps its own window in the list.
    expect(selfWindows(held, '4-3').map((w) => w.key)).toEqual(['1-1', '4-2', '4-3']);
    expect(selfWindows(undefined)).toEqual([]);
  });
});

describe('self module in the plan', () => {
  const list = [
    self('a', SelfModuleState.SELF_MODULE_STATE_APPROVED, 4, 3),
    self('b', SelfModuleState.SELF_MODULE_STATE_APPROVED, 0, 0, 15),
    self('c', SelfModuleState.SELF_MODULE_STATE_PROPOSED, 4, 2),
    self('d', SelfModuleState.SELF_MODULE_STATE_REVISION_REQUESTED, 0, 0),
  ];

  it('holds a window only when approved; a proposal takes none', () => {
    const m = model(list);
    expect(m.cells(4).map((c) => c.selfs.map((s) => s.id))).toEqual([[], [], ['a']]);
    expect(approved(list).map((s) => s.id)).toEqual(['a', 'b']);
    expect(m.selfModules.map((s) => s.id)).toEqual(['a', 'b']);
  });

  it('lists the ones without a window and the ones that do not count yet', () => {
    const m = model(list);
    expect(m.selfNoFixed.map((s) => s.id)).toEqual(['b']);
    expect(m.selfPending.map((s) => s.id)).toEqual(['c', 'd']);
    expect(m.selfOutside.map((s) => s.id)).toEqual(['b', 'c', 'd']);
  });

  it('says the state in a word', () => {
    expect(stateKey(list[0]!)).toBe('plan.self.step.approved');
    expect(stateKey(list[2]!)).toBe('plan.self.chip.proposed');
    expect(stateKey(list[3]!)).toBe('plan.self.chip.revision');
  });
});

describe('the key of an attempt to send the self-module form', () => {
  it('stays the same for a second tap and a retry, and is new once the change went through', () => {
    let n = 0;
    const attempt = new Attempt(() => `key-${++n}`);
    expect(attempt.keyFor('t', 'a')).toBe('key-1');
    expect(attempt.keyFor('t', 'a')).toBe('key-1');
    attempt.done();
    expect(attempt.keyFor('t', 'a')).toBe('key-2');
  });

  it('is new when the form was edited after a lost answer, and the same again for the resend of that edit', () => {
    let n = 0;
    const attempt = new Attempt(() => `key-${++n}`);
    expect(attempt.keyFor('t', 'a')).toBe('key-1');
    expect(attempt.keyFor('t', 'b')).toBe('key-2');
    expect(attempt.keyFor('t', 'b')).toBe('key-2');
  });

  it('is new for another target with the same content, so a replay never reaches another self module', () => {
    let n = 0;
    const attempt = new Attempt(() => `key-${++n}`);
    expect(attempt.keyFor('child-1|new', 'a')).toBe('key-1');
    expect(attempt.keyFor('child-2|new', 'a')).toBe('key-2');
    expect(attempt.keyFor('child-2|sm-9', 'a')).toBe('key-3');
    expect(attempt.keyFor('child-2|sm-9', 'a')).toBe('key-3');
  });
});
