import { CoachingAppointment } from '../../../../gen/schulkern/epochs/v1/coaching';
import { Offering } from '../../../../gen/schulkern/epochs/v1/offerings';
import { EnrolmentStatus, GetWeekGridResponse, GridWindow, Plan } from '../../../../gen/schulkern/epochs/v1/plans';
import { SelfModule, SelfModuleState } from '../../../../gen/schulkern/epochs/v1/self_modules';
import { placedIn } from '../coaching/coaching';
import file from './placement.cases.json';
import { PlanModel, WEEKDAYS, inOrder, ownTimes, rivals } from './plan';
import { dayModules, weekCells } from './week';

// The placement rule on the cases that the server and the PDF read too, and what an extra window makes of several times (REQ-CUST-ACAD-064).

type Case = (typeof file.cases)[number];

/** The plan of a case: every offering enrolled, every self module approved. */
function planOf(c: Case, enrolled: (id: string) => boolean = () => true) {
  const items = c.items.map((i) => {
    const [id, kind, weekday, startsAt, endsAt, first, last] = i.split(' ');
    return { id, kind, weekday: Number(weekday), startsAt, endsAt, first: Number(first ?? 0), last: Number(last ?? 0) };
  });
  const extraWindows = c.extra.map((x) => {
    const [weekday, startsAt, endsAt, row] = x.split(' ');
    return GridWindow.fromPartial({ weekday: Number(weekday), startsAt, endsAt, row: Number(row.slice(1)) });
  });
  const lines = new Set(extraWindows.map((w) => w.row));
  const windows = c.windows.map((w) => {
    const [weekday, position, startsAt, endsAt, fixed] = w.split(' ');
    let row = Number(position);
    for (let line = 1; line <= row; line++) if (lines.has(line)) row++;
    return GridWindow.fromPartial({
      weekday: Number(weekday),
      position: Number(position),
      startsAt,
      endsAt,
      fixed: !!fixed,
      row,
    });
  });
  const offerings = items
    .filter((i) => i.kind === 'offering')
    .map((i) =>
      Offering.fromPartial({
        ...{ id: i.id, moduleTitle: i.id, startsAt: i.startsAt, endsAt: i.endsAt },
        fields: i.first
          ? { weekday: i.weekday, firstWindow: i.first, lastWindow: i.last }
          : { weekday: i.weekday, ownStart: i.startsAt, ownEnd: i.endsAt },
      }),
    );
  const model = new PlanModel(
    GetWeekGridResponse.fromPartial({ windows, extraWindows, offerings }),
    Plan.fromPartial({
      enrolments: offerings
        .filter((o) => enrolled(o.id))
        .map((o) => ({ id: `e-${o.id}`, offeringId: o.id, status: EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED })),
      selfModules: items
        .filter((i) => i.kind === 'self')
        .map((i) =>
          SelfModule.fromPartial({
            ...{ id: i.id, startsAt: i.startsAt, endsAt: i.endsAt },
            state: SelfModuleState.SELF_MODULE_STATE_APPROVED,
            fields: { title: i.id, weekday: i.weekday },
          }),
        ),
    }),
  );
  const coaching = items
    .filter((i) => i.kind === 'coaching')
    .map((i) =>
      CoachingAppointment.fromPartial({ id: i.id, weekday: i.weekday, startsAt: i.startsAt, endsAt: i.endsAt }),
    );
  return { model, coaching };
}

describe('the placement of a week', () => {
  for (const c of file.cases)
    it(c.name, () => {
      const { model, coaching } = planOf(c);
      const rows: Record<string, number[]> = {};
      for (const day of WEEKDAYS)
        for (const cell of model.cells(day))
          for (const x of [
            ...cell.held.map((h) => h.offering),
            ...cell.selfs,
            ...placedIn(coaching, day, cell.window.startsAt, cell.window.endsAt),
          ])
            (rows[x.id] ??= []).push(cell.window.row);
      expect(rows).toEqual(c.rows);
    });
});

describe('an extra window that several times share (UJ-15.S63)', () => {
  const shared = file.cases.find((c) => c.rows.c)!;

  it('clashes only by the real times: what follows each other is neither swapped nor doubled', () => {
    const { model } = planOf(shared, (id) => id === 'a' || id === 'b');
    const cell = model.cells(2).find((c) => c.extra)!;
    const [a, b, c] = ['a', 'b', 'c'].map((id) => cell.options.find((o) => o.id === id)!);
    expect(rivals(cell, a).held).toEqual([]);
    expect(rivals(cell, b).held).toEqual([]);
    expect(rivals(cell, c).held.map((h) => h.offering.id)).toEqual(['a', 'b']);
    // The same two in a window of the grid are a double booking.
    expect(rivals({ ...cell, extra: false }, a).held.map((h) => h.offering.id)).toEqual(['b']);
  });

  it('shows every module it holds with its own time', () => {
    const { model } = planOf(shared, (id) => id === 'a' || id === 'b');
    const slots = weekCells(model, 2).find((c) => c.cell.extra)!.slots;
    expect(slots.map((s) => [s.offering.id, s.when, s.doubled])).toEqual([
      ['a', '15:15–16:00', ''],
      ['b', '16:00–16:45', ''],
    ]);
    expect(dayModules(model, 2).map((o) => o.id)).toEqual(['a', 'b']);
  });

  it('puts its modules in the order of the day, whichever was picked first', () => {
    const { model } = planOf(shared, (id) => id === 'a' || id === 'b');
    model.plan.enrolments.reverse();
    model.grid.offerings.reverse();
    const cell = model.cells(2).find((c) => c.extra)!;
    expect(cell.held.map((h) => h.offering.id)).toEqual(['a', 'b']);
    expect(cell.options.map((o) => o.id)).toEqual(['c', 'a', 'b']);
    const cards = [{ startsAt: '16:00' }, { startsAt: '15:15' }];
    expect(inOrder(true, cards).map((c) => c.startsAt)).toEqual(['15:15', '16:00']);
    expect(inOrder(false, cards)).toEqual(cards);
  });

  it('keeps a waitlisted choice that overlaps nothing as a choice of its own', () => {
    const { model } = planOf(shared, (id) => id === 'a' || id === 'b');
    model.plan.enrolments[1].status = EnrolmentStatus.ENROLMENT_STATUS_WAITLISTED;
    const cell = model.cells(2).find((c) => c.extra)!;
    expect(cell.held.map((h) => h.offering.id)).toEqual(['a', 'b']);
    expect(cell.waiting).toEqual([]);
  });

  it('names the own time only when the window does not say it', () => {
    const w = GridWindow.fromPartial({ startsAt: '10:15', endsAt: '11:45' });
    expect(ownTimes(Offering.fromPartial({ startsAt: '10:00', endsAt: '11:30' }), w)).toBe('10:00–11:30');
    expect(ownTimes(Offering.fromPartial({ startsAt: '10:15', endsAt: '11:45' }), w)).toBe('');
  });
});
