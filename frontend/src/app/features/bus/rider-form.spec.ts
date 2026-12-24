import { BusDirection, BusRider, BusRoute } from '../../../gen/schulkern/bus/v1/routes';
import cases from './rider-form.cases.json';
import {
  checkDays,
  choices,
  draftRides,
  everyDay,
  laterWeeks,
  moveTo,
  mustChoose,
  openOn,
  riderDraft,
  tablesOn,
  timed,
  unserved,
  yearEnd,
} from './rider-form';

const OUT = BusDirection.BUS_DIRECTION_OUT;
const HOME = BusDirection.BUS_DIRECTION_HOME;
const today = { year: 2027, month: 1, day: 11 };
const day = (d: number) => ({ year: 2027, month: 1, day: d });
const nord = BusRoute.fromPartial({
  name: 'Nord',
  timetables: [
    {
      fromDay: day(4),
      lastDay: day(31),
      outWeekdays: [1, 2, 3, 4, 5],
      homeWeekdays: [1, 2, 4, 5],
      stops: [
        { id: 'b', name: 'B', outTime: '07:28', homeTime: '15:58' },
        { id: 'a', name: 'A', outTime: '07:20', homeTime: '' },
      ],
    },
    { fromDay: { year: 2027, month: 2, day: 1 }, outWeekdays: [1], stops: [{ id: 'a', name: 'A', outTime: '07:25' }] },
  ],
});
const routes = tablesOn([nord], today);
const rider = (weeks: Parameters<typeof BusRider.fromPartial>[0]['weeks'], lastYear?: BusRider['lastYear']) =>
  BusRider.fromPartial({ studentId: 's', studentName: 'Mael Wyss', version: 2n, weeks, lastYear });

describe('the rides of a child', () => {
  it('opens on the week that holds today, else on the next one from its first day, each with its own end', () => {
    const now = { fromDay: day(4), lastDay: day(31), rides: [{ weekday: 1, direction: OUT, stopId: 'a' }] };
    const next = {
      fromDay: { year: 2027, month: 2, day: 1 },
      lastDay: { year: 2027, month: 7, day: 9 },
      open: true,
      rides: [{ weekday: 2, direction: HOME, stopId: 'b' }],
    };
    // Sunday 31 January is the end that the office gave it: opened and saved unchanged, the week from 1 February stays as it is.
    expect(riderDraft(rider([now, next]), today)).toMatchObject({
      from: '11.01.2027',
      last: '31.01.2027',
      stops: { '1-1': 'a' },
    });
    expect(riderDraft(rider([next]), today)).toMatchObject({ from: '01.02.2027', last: '', stops: { '2-2': 'b' } });
    expect(riderDraft(rider([]), today)).toMatchObject({ from: '11.01.2027', stops: {}, version: 2n });
  });

  it('opens with what she rode last year while nothing is entered for this one', () => {
    const last = BusRider.fromPartial({
      lastYear: { fromDay: day(18), open: true, rides: [{ weekday: 1, direction: OUT, stopId: 'a' }] },
    }).lastYear;
    expect(riderDraft(rider([], last), today)).toMatchObject({ from: '18.01.2027', last: '', stops: { '1-1': 'a' } });
    const years = [{ firstDay: day(1), lastDay: day(20) }, { lastDay: day(31) }].map((y) => ({
      firstDay: undefined,
      ...y,
    }));
    expect([
      yearEnd(years, day(20)),
      yearEnd(years, day(21)),
      yearEnd(years, { year: 2028, month: 1, day: 1 }),
    ]).toEqual([day(20), day(31), undefined]);
  });

  it('opens any day of any week as the oracle of the server does', () => {
    const wire = (iso: string) => {
      const [year, month, date] = iso.split('-').map(Number);
      return { year: year!, month: month!, day: date! };
    };
    const shown = (iso: string) => iso.split('-').reverse().join('.');
    expect(cases.length).toBeGreaterThan(20);
    for (const c of cases) {
      const r = rider(
        c.weeks.map((w) => ({
          fromDay: wire(w.from),
          lastDay: wire(w.last),
          open: w.open,
          rides: Object.entries(w.stops).map(([at, stopId]) => ({
            weekday: Number(at[0]),
            direction: Number(at[2]),
            stopId: stopId!,
          })),
        })),
      );
      const d = openOn(r, wire(c.day));
      expect({ from: d.from, last: d.last, stops: d.stops }).toEqual({
        from: shown(c.day),
        last: c.last && shown(c.last),
        stops: c.stops,
      });
      // The same by *Gilt ab* in a form that was opened on another day.
      const moved = moveTo(openOn(r, today), r, shown(c.day));
      expect({ ...moved, opened: d.opened }).toEqual(d);
      expect(draftRides(d, []).length).toBe(Object.keys(c.stops).length);
    }
  });

  it('brings the week of another first day into the form only while nothing is changed in it', () => {
    const ride = (weekday: number, stopId: string) => ({ weekday, direction: OUT, stopId });
    const february = (d: number) => ({ year: 2027, month: 2, day: d });
    // Hofmatt until 31 January, Thun from 1 February, on Tuesdays another stop from 8 February on.
    const mael = rider([
      { fromDay: day(11), lastDay: day(31), rides: [ride(1, 'a')] },
      { fromDay: february(1), lastDay: february(7), rides: [ride(1, 'b'), ride(2, 'b')] },
      {
        fromDay: february(8),
        lastDay: { year: 2027, month: 7, day: 2 },
        open: true,
        rides: [ride(1, 'b'), ride(2, 'a')],
      },
    ]);
    const d = riderDraft(mael, today);
    expect(moveTo(d, mael, '01.02.2027')).toMatchObject({ last: '07.02.2027', stops: { '1-1': 'b', '2-1': 'b' } });
    expect(moveTo(d, mael, '1.2.20')).toEqual({ ...d, from: '1.2.20' });
    expect(moveTo(moveTo(d, mael, '01.02.2027'), mael, '09.02.2027')).toMatchObject({
      last: '',
      stops: { '2-1': 'a' },
    });
    const changed = { ...d, stops: { '1-1': 'b' } };
    expect(moveTo(changed, mael, '01.02.2027')).toEqual({ ...changed, from: '01.02.2027' });
    expect(moveTo({ ...d, last: '20.01.2027' }, mael, '01.02.2027').stops).toEqual({ '1-1': 'a' });
  });

  it('asks for another stop where no line stops any more this year, but never for one that is agreed', () => {
    const { lastYear } = BusRider.fromPartial({
      lastYear: {
        fromDay: day(18),
        open: true,
        rides: ['a', 'gone'].map((stopId, i) => ({ weekday: i + 1, direction: OUT, stopId })),
      },
    });
    const d = riderDraft(rider([], lastYear), today);
    const must = (x: typeof d, weekday: number) => mustChoose(x, [nord], day(18), weekday, OUT);
    expect([must(d, 1), must(d, 2), must(d, 3)]).toEqual([false, true, false]);
    expect(must({ ...d, stops: { ...d.stops, '2-1': '' } }, 2)).toBe(false);
    expect(must({ ...d, lastYear: false }, 2)).toBe(false);
    // Another first day keeps last year's week: there is none of this year to take its place.
    expect(moveTo(d, rider([], lastYear), '25.01.2027').stops).toEqual(d.stops);
  });

  it('offers the stops served on that day in that direction, by time', () => {
    expect(choices(routes, 1, OUT).map((c) => c.stop)).toEqual(['A', 'B']);
    expect(choices(routes, 1, HOME).map((c) => c.stop)).toEqual(['B']);
    expect(choices(routes, 3, HOME)).toEqual([]);
  });

  it('takes Monday for every day the stop is served, and sends only rides that exist', () => {
    const d = { ...riderDraft(rider([]), today), stops: { '1-1': 'a', '1-2': 'b', '4-1': 'b' } };
    const stops = everyDay(d, routes, 1);
    expect(stops).toEqual({
      '1-1': 'a',
      '2-1': 'a',
      '3-1': 'a',
      '4-1': 'a',
      '5-1': 'a',
      '1-2': 'b',
      '2-2': 'b',
      '4-2': 'b',
      '5-2': 'b',
    });
    expect(draftRides({ ...d, stops }, routes)).toHaveLength(9);
    expect(draftRides({ ...d, stops: { '1-1': 'gone', '3-2': 'b', '2-1': 'a' } }, routes)).toEqual([
      expect.objectContaining({ weekday: 2, direction: OUT, stopId: 'a' }),
    ]);
  });

  it('keeps an agreed ride that the bus does not make, and drops a stop nobody agreed', () => {
    const weeks = [{ fromDay: day(4), open: true, rides: [{ weekday: 3, direction: HOME, stopId: 'b' }] }];
    const d = riderDraft(rider(weeks), today);
    expect(timed(d.opened, routes).map((r) => r.time)).toEqual(['']);
    expect(timed([{ ...d.opened[0]!, weekday: 1 }], routes).map((r) => r.time)).toEqual(['15:58']);
    expect(unserved(d, routes, 3, HOME)?.stopId).toBe('b');
    expect(unserved(d, routes, 1, OUT)).toBeUndefined();
    expect(draftRides(d, routes)).toEqual([expect.objectContaining({ weekday: 3, direction: HOME, stopId: 'b' })]);
    expect(draftRides({ ...d, stops: { '3-2': 'a' } }, routes)).toEqual([]);
  });

  it('takes the timetable of the first day of the form', () => {
    const later = tablesOn([nord], { year: 2027, month: 2, day: 5 });
    expect(choices(later, 1, OUT)).toEqual([{ stopId: 'a', route: 'Nord', stop: 'A', time: '07:25' }]);
    const over = BusRoute.fromPartial({ ...nord, timetables: nord.timetables.slice(0, 1) });
    expect(tablesOn([over], { year: 2027, month: 2, day: 5 })).toEqual([]);
  });

  it('names what stays behind the week', () => {
    const { weeks } = rider([
      { fromDay: day(11), lastDay: day(24) },
      { fromDay: day(25), lastDay: day(31), open: true },
    ]);
    // Without a last day the week holds until the next one that the office entered begins.
    expect(laterWeeks(weeks, today).map((w) => w.fromDay?.day)).toEqual([25]);
    // Behind a last day holds whatever held before.
    expect(laterWeeks(weeks, today, day(13)).map((w) => [w.fromDay?.day, w.lastDay?.day])).toEqual([
      [14, 24],
      [25, 31],
    ]);
    expect(laterWeeks(weeks, day(25))).toEqual([]);
    expect(laterWeeks(weeks, today, day(31))).toEqual([]);
  });

  it('refuses a day before today and a last day before the first', () => {
    const d = riderDraft(rider([]), today);
    expect(checkDays(d, today)).toEqual({ from: today, last: undefined, errors: {} });
    expect(checkDays({ ...d, from: '10.01.2027' }, today).errors).toEqual({ from: 'bus.error.dayPast' });
    expect(checkDays({ ...d, from: 'x', last: 'y' }, today).errors).toEqual({
      from: 'bus.error.day',
      last: 'bus.error.day',
    });
    expect(checkDays({ ...d, from: '18.01.2027', last: '17.01.2027' }, today).errors).toEqual({
      last: 'bus.error.dayOrder',
    });
  });
});
