import { Epoch, EpochState } from '../../../../gen/schulkern/epochs/v1/catalog';
import { ModuleKind } from '../../../../gen/schulkern/epochs/v1/modules';
import { Offering } from '../../../../gen/schulkern/epochs/v1/offerings';
import { Enrolment, EnrolmentStatus, GetWeekGridResponse, Plan } from '../../../../gen/schulkern/epochs/v1/plans';
import { PlanModel } from './plan';
import { noFixedTenths } from './nofixed-block';
import { dayModules, defaultEpoch, openEpochs, openItems, runsOn, weekCells, weekState } from './week';

const window = (weekday: number, position: number, fixed = false) => ({
  weekday,
  position,
  startsAt: '08:30',
  endsAt: '09:30',
  fixed,
  label: fixed ? 'Coaching' : '',
});

const offering = (id: string, weekday: number, first: number, last: number) =>
  Offering.fromPartial({
    id,
    moduleTitle: id,
    moduleKind: ModuleKind.MODULE_KIND_GUIDED,
    fields: { weekday, firstWindow: first, lastWindow: last },
  });

const enrolment = (id: string, offeringId: string, status: EnrolmentStatus, trial = false) =>
  Enrolment.fromPartial({ id, offeringId, status, trial });

const grid = GetWeekGridResponse.fromPartial({
  windows: [window(2, 1), window(2, 2), window(2, 3, true), window(2, 4), window(2, 5)],
  offerings: [offering('math', 2, 1, 1), offering('hand', 2, 2, 2), offering('holz', 2, 4, 5)],
});

const model = (enrolments: Enrolment[]) => new PlanModel(grid, Plan.fromPartial({ enrolments }));

const epoch = (number: number, state: EpochState) => Epoch.fromPartial({ id: `e${number}`, number, state });

describe('my week', () => {
  it('says what an enrolment waits for', () => {
    expect(weekState(undefined)).toBeUndefined();
    expect(weekState(enrolment('a', 'x', EnrolmentStatus.ENROLMENT_STATUS_PENDING))).toBe('pending');
    expect(weekState(enrolment('a', 'x', EnrolmentStatus.ENROLMENT_STATUS_PENDING, true))).toBe('trialPending');
    expect(weekState(enrolment('a', 'x', EnrolmentStatus.ENROLMENT_STATUS_REQUESTED))).toBe('requested');
    expect(weekState(enrolment('a', 'x', EnrolmentStatus.ENROLMENT_STATUS_WAITLISTED))).toBe('waitlisted');
    expect(weekState(enrolment('a', 'x', EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED, true))).toBe('trial');
    expect(weekState(enrolment('a', 'x', EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED))).toBeUndefined();
  });

  it('opens on the running epoch, else the first that is not over', () => {
    const list = [
      epoch(1, EpochState.EPOCH_STATE_DONE),
      epoch(2, EpochState.EPOCH_STATE_PLANNED),
      epoch(3, EpochState.EPOCH_STATE_RUNNING),
    ];
    expect(openEpochs(list).map((e) => e.number)).toEqual([2, 3]);
    expect(defaultEpoch(list)?.number).toBe(3);
    expect(defaultEpoch(list.slice(0, 2))?.number).toBe(2);
    expect(defaultEpoch([])).toBeUndefined();
  });

  it('runs today only inside the epoch dates', () => {
    const e = Epoch.fromPartial({
      dates: { firstDay: { year: 2026, month: 8, day: 17 }, lastDay: { year: 2026, month: 10, day: 9 } },
    });
    expect(runsOn(e, { year: 2026, month: 10, day: 6 })).toBe(true);
    expect(runsOn(e, { year: 2026, month: 10, day: 12 })).toBe(false);
    expect(runsOn(e, { year: 2026, month: 8, day: 14 })).toBe(false);
    expect(runsOn(undefined, { year: 2026, month: 10, day: 6 })).toBe(false);
  });

  it('leaves out the window a module covers and lets the module span two rows', () => {
    const m = model([
      enrolment('e1', 'math', EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED),
      enrolment('e2', 'holz', EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED),
      enrolment('e3', 'hand', EnrolmentStatus.ENROLMENT_STATUS_PENDING),
    ]);
    const cells = weekCells(m, 2);
    expect(cells.map((c) => c.cell.window.position)).toEqual([1, 2, 3, 4]);
    expect(cells.map((c) => c.span)).toEqual([1, 1, 1, 2]);
    expect(cells[1].slots.map((s) => s.state)).toEqual(['pending']);
    expect(dayModules(m, 2).map((o) => o.id)).toEqual(['math', 'holz']);
  });

  it('shows both modules of a window that two hold, each with the name of the other', () => {
    const m = model([
      enrolment('e1', 'holz', EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED),
      enrolment('e2', 'math', EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED),
    ]);
    const holz = m.grid.offerings.find((o) => o.id === 'holz')!;
    m.grid.offerings.find((o) => o.id === 'math')!.fields = holz.fields;
    const [shared] = weekCells(m, 2).filter((c) => c.slots.length > 1);
    expect(shared.slots.map((s) => [s.offering.id, s.doubled !== ''])).toEqual([
      ['holz', true],
      ['math', true],
    ]);
    expect(dayModules(m, 2).map((o) => o.id)).toEqual(['holz', 'math']);
  });

  it('lists what is not settled, a confirmed trial excluded', () => {
    const m = model([
      enrolment('e1', 'math', EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED),
      enrolment('e3', 'hand', EnrolmentStatus.ENROLMENT_STATUS_WAITLISTED),
      enrolment('e4', 'holz', EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED, true),
      enrolment('e5', 'gone', EnrolmentStatus.ENROLMENT_STATUS_PENDING),
    ]);
    expect(openItems(m).map((i) => [i.offering.id, i.state])).toEqual([['hand', 'waitlisted']]);
  });
});

describe('the WS without a fixed time', () => {
  it('counts what the server totals: requested and confirmed, never a trial, pending or waitlisted', () => {
    const own = (id: string, tenths: number) =>
      Offering.fromPartial({ id, moduleTitle: id, workloadTenths: tenths, fields: { weekday: 0 } });
    const free = new PlanModel(
      GetWeekGridResponse.fromPartial({
        windows: [],
        offerings: [own('a', 10), own('b', 15), own('c', 20), own('d', 5), own('e', 30)],
      }),
      Plan.fromPartial({
        enrolments: [
          enrolment('1', 'a', EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED),
          enrolment('2', 'b', EnrolmentStatus.ENROLMENT_STATUS_REQUESTED),
          enrolment('3', 'c', EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED, true),
          enrolment('4', 'd', EnrolmentStatus.ENROLMENT_STATUS_PENDING),
          enrolment('5', 'e', EnrolmentStatus.ENROLMENT_STATUS_WAITLISTED),
        ],
      }),
    );
    expect(noFixedTenths(free)).toBe(25);
  });
});
