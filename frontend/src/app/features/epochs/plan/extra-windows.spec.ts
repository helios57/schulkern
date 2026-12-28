import { Offering } from '../../../../gen/schulkern/epochs/v1/offerings';
import { EnrolmentStatus, GetWeekGridResponse, GridWindow, Plan } from '../../../../gen/schulkern/epochs/v1/plans';
import { SelfModule, SelfModuleState } from '../../../../gen/schulkern/epochs/v1/self_modules';
import { freeWindows } from '../coach/coach';
import { PlanModel, gridLines, holds } from './plan';
import { selfWindows } from './self-module';
import { dayModules, weekCells, weekLayout } from './week';

// The extra windows of a student's week (REQ-CUST-ACAD-064; UJ-15.S61): Tuesday W1, W2 (a long module may take both), a gap with an
// extra window, W3; Monday W1–W3 and an extra window in the break between W1 and W2.
const window = (weekday: number, position: number, row: number, startsAt: string, endsAt: string): GridWindow => ({
  weekday,
  position,
  row,
  number: position,
  startsAt,
  endsAt,
  fixed: false,
  label: '',
});
const own = (id: string, weekday: number, startsAt: string, endsAt: string) =>
  Offering.fromPartial({
    id,
    moduleTitle: id,
    startsAt,
    endsAt,
    fields: { weekday, ownStart: startsAt, ownEnd: endsAt },
  });
const grid = GetWeekGridResponse.fromPartial({
  windows: [
    window(1, 1, 1, '08:30', '09:30'),
    window(1, 2, 3, '10:00', '11:00'),
    window(1, 3, 5, '13:30', '14:30'),
    window(2, 1, 1, '08:30', '09:30'),
    window(2, 2, 3, '09:30', '10:30'),
    window(2, 3, 5, '13:30', '14:30'),
  ],
  extraWindows: [window(1, 0, 2, '09:35', '09:55'), window(2, 0, 4, '12:15', '13:15')],
  offerings: [
    own('kochen', 2, '12:15', '13:15'),
    own('znueni', 1, '09:35', '09:55'),
    Offering.fromPartial({
      id: 'lang',
      moduleTitle: 'lang',
      startsAt: '08:30',
      endsAt: '10:30',
      fields: { weekday: 2, firstWindow: 1, lastWindow: 2 },
    }),
  ],
});
const model = (ids: string[], selfModules: SelfModule[] = []) =>
  new PlanModel(
    grid,
    Plan.fromPartial({
      selfModules,
      enrolments: ids.map((id) => ({
        id: `e-${id}`,
        offeringId: id,
        status: EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED,
      })),
    }),
  );
const times = (cells: { window: GridWindow }[]) => cells.map((c) => c.window.startsAt);
const none = () => false;

describe('the extra windows of a week', () => {
  it('stand in the order of the day, with the offerings of that time to choose, before one is chosen', () => {
    const cells = model([]).cells(2);
    expect(times(cells)).toEqual(['08:30', '09:30', '12:15', '13:30']);
    expect(cells.map((c) => c.extra)).toEqual([false, false, true, false]);
    expect(cells[2].options.map((o) => o.id)).toEqual(['kochen']);
    expect(holds(cells[2])).toBe(false);
    expect(model(['kochen']).cells(2)[2].chosen?.id).toBe('kochen');
  });

  it('show outside the planner only when they hold a module, a self module or what the view adds', () => {
    expect(times(weekCells(model([]), 2).map((c) => c.cell))).toEqual(['08:30', '09:30', '13:30']);
    expect(times(weekCells(model(['kochen']), 2).map((c) => c.cell))).toContain('12:15');
    expect(times(weekCells(model([]), 2, (w) => w.startsAt === '12:15').map((c) => c.cell))).toContain('12:15');
  });

  it('are no window of her grid: not counted, not free, not for a self module', () => {
    const m = model(['kochen']);
    expect(m.progress(2)).toBe('0/3');
    expect(freeWindows(m, String)).toEqual(['1 08:30', '1 10:00', '1 13:30', '2 08:30', '2 09:30', '2 13:30']);
    expect(selfWindows(m).map((w) => w.startsAt)).not.toContain('12:15');
  });

  it('take a self module of a former grid by its real time', () => {
    const self = SelfModule.fromPartial({
      id: 's',
      state: SelfModuleState.SELF_MODULE_STATE_APPROVED,
      startsAt: '12:20',
      endsAt: '13:00',
      fields: { title: 'Kurzfilm', weekday: 2, window: 3 },
    });
    const cells = model([], [self]).cells(2);
    expect(cells.map((c) => c.selfs.length)).toEqual([0, 0, 1, 0]);
  });

  it('let a long module span the line another weekday has between its windows, and leave no line for a hidden one', () => {
    const line = (m: PlanModel) => weekLayout(m, none)[1].map((c) => [c.cell.window.startsAt, c.line, c.lines]);
    expect(line(model(['lang', 'znueni']))).toEqual([
      ['08:30', 2, 3],
      ['13:30', 5, 1],
    ]);
    expect(line(model(['lang']))).toEqual([
      ['08:30', 2, 2],
      ['13:30', 4, 1],
    ]);
  });

  it('number the lines from the second one of the CSS grid, without gaps', () => {
    const line = gridLines(grid.windows);
    expect(grid.windows.slice(0, 3).map(line)).toEqual([2, 3, 4]);
  });

  it('list a module that stands in two windows once under Als Nächstes', () => {
    const both = GetWeekGridResponse.fromPartial({
      windows: grid.windows,
      offerings: [own('breit', 2, '09:00', '10:00')],
    });
    const m = new PlanModel(
      both,
      Plan.fromPartial({
        enrolments: [{ id: 'e', offeringId: 'breit', status: EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED }],
      }),
    );
    expect(dayModules(m, 2).map((o) => o.id)).toEqual(['breit']);
  });
});
