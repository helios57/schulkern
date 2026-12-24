import { BusDirection, BusRoute, RideChange, StudentRide } from '../../../gen/schulkern/bus/v1/routes';
import { changeLine, rideLines } from './ride-text';
import { checkRoute, laterOf, moved, routeDraft, withStop, knownAs } from './route-form';

const north = BusRoute.fromPartial({
  id: 'r',
  name: 'Route Nord',
  seats: 16,
  version: 3n,
  timetables: [
    {
      fromDay: { year: 2027, month: 1, day: 11 },
      outWeekdays: [1, 2],
      arrivesAt: '07:50',
      homeWeekdays: [1],
      departsAt: '15:50',
      stops: [
        { id: 'a', name: 'Hofmatt', outTime: '07:20', homeTime: '16:10' },
        { id: 'b', name: 'Dorfplatz', outTime: '07:28', homeTime: '' },
      ],
    },
  ],
});
const today = { year: 2027, month: 1, day: 11 };

describe('the form of a line', () => {
  it('saves what it opened with, and reads times as people type them', () => {
    expect(checkRoute(routeDraft(today, north), today)).toEqual({
      route: north,
      errors: { stopName: {}, stopTime: {} },
    });
    const typed = { ...routeDraft(today, north), arrives: '0755', seats: '' };
    expect(checkRoute(typed, today).route).toMatchObject({ seats: 0, timetables: [{ arrivesAt: '07:55' }] });
  });

  it('drops the times of a direction in which the bus does not drive', () => {
    const d = { ...routeDraft(today, north), homeDays: [] };
    expect(checkRoute(d, today).route).toMatchObject({
      timetables: [{ departsAt: '', stops: [{ homeTime: '' }, { homeTime: '' }] }],
    });
  });

  it('names every wrong field and saves nothing', () => {
    const d = routeDraft(today, north);
    const wrong = checkRoute(
      {
        ...d,
        name: ' ',
        seats: '0',
        arrives: 'x',
        stops: [
          { ...d.stops[0]!, name: '', out: '07:20', home: '15:50' },
          { ...d.stops[1]!, out: '', home: '' },
        ],
      },
      today,
    );
    expect(wrong).toEqual({
      errors: {
        name: 'bus.error.name',
        seats: 'bus.error.seats',
        arrives: 'bus.error.time',
        stopName: { 0: 'bus.error.stopName' },
        stopTime: { 0: 'bus.error.afterDeparture', 1: 'bus.error.noTime' },
      },
    });
    expect(checkRoute({ ...d, stops: [{ ...d.stops[0]!, out: '07:50' }] }, today).errors.stopTime).toEqual({
      0: 'bus.error.beforeArrival',
    });
    expect(checkRoute({ ...d, outDays: [], homeDays: [], stops: [] }, today).errors).toMatchObject({
      days: 'bus.error.days',
      stops: 'bus.error.stops',
    });
  });

  it('holds from a day on, and a direction that runs stops somewhere', () => {
    const d = routeDraft(today, north);
    expect(checkRoute({ ...d, from: '10.01.2027' }, today).errors.from).toBe('bus.error.dayPast');
    expect(checkRoute({ ...d, from: 'x' }, today).errors.from).toBe('bus.error.day');
    const nowhere = { ...d, stops: [{ ...d.stops[0]!, out: '' }] };
    expect(checkRoute(nowhere, today).errors.stopTime).toEqual({ 0: 'bus.error.noTimeOut' });
    expect(checkRoute({ ...d, stops: [d.stops[1]!] }, today).errors.stopTime).toEqual({ 0: 'bus.error.noTimeHome' });
  });

  it('opens a coming timetable on its day and names what is entered for later', () => {
    const february = { year: 2027, month: 2, day: 1 };
    const line = BusRoute.fromPartial({
      ...north,
      timetables: [
        north.timetables[0]!,
        { ...north.timetables[0]!, fromDay: february, lastDay: { ...february, day: 28 } },
      ],
    });
    const now = routeDraft(today, line);
    expect([now.from, now.opened]).toEqual(['11.01.2027', undefined]);
    expect(laterOf(now, line)).toEqual({ from: [february], last: { ...february, day: 28 } });
    const coming = routeDraft(today, line, line.timetables[1]);
    expect([coming.from, coming.opened]).toEqual(['01.02.2027', february]);
    expect(laterOf(coming, line).from).toEqual([]);
    expect(laterOf({ ...now, from: '01.03.2027' }, line).from).toEqual([]);
    // On the day of another prepared timetable the form takes its place; on its own day it replaces nothing.
    expect(laterOf({ ...now, from: '01.02.2027' }, line).replaced).toEqual(february);
    expect(laterOf(coming, line).replaced).toBeUndefined();
  });

  it('offers the stop that the line had under a name, in the same direction', () => {
    const known = [
      { id: 'old', name: 'Bahnhof', out: true, home: false, lastDay: { year: 2027, month: 1, day: 31 } },
      { id: 'a', name: 'Hofmatt', out: true, home: true, lastDay: undefined },
    ];
    const d = routeDraft(today, north);
    const typed = (name: string, out: string, home: string) => ({ row: 9, id: '', name, out, home });
    expect(knownAs(d, typed(' bahnhof', '07:35', ''), known)?.id).toBe('old');
    expect(knownAs(d, typed('Bahnhof', '', '16:05'), known)).toBeUndefined();
    expect(knownAs(d, { ...typed('Bahnhof', '07:35', ''), fresh: true }, known)).toBeUndefined();
    // Hofmatt stands in the draft already: another one of the name is another stop.
    expect(knownAs(d, typed('Hofmatt', '07:22', ''), known)).toBeUndefined();
    const twice = { ...d, stops: [...d.stops, typed('Bahnhof', '07:35', '')] };
    expect(checkRoute(twice, today, known).errors.stopName[2]).toBe('bus.error.stopKnown');
    const taken = { ...d, stops: [...d.stops, { ...typed('Bahnhof', '07:35', ''), id: 'old' }] };
    expect(checkRoute(taken, today, known).route?.timetables[0]?.stops[2]).toMatchObject({ id: 'old', fresh: false });
  });

  it('moves a stop and adds one with a row of its own', () => {
    const stops = withStop(routeDraft(today, north).stops);
    expect(stops.map((s) => s.row)).toEqual([0, 1, 2]);
    expect(moved(stops, 2, -1).map((s) => s.row)).toEqual([0, 2, 1]);
    expect(withStop([]).map((s) => s.row)).toEqual([0]);
  });
});

describe('the texts of the rides', () => {
  const texts = {
    locale: () => 'de-CH' as const,
    t: (key: string, p?: object) => `${key} ${Object.values(p ?? {}).join('|')}`.trim(),
  };

  it('puts the days of one stop together, the way out first', () => {
    const ride = (weekday: number, direction: BusDirection, stopId: string) =>
      StudentRide.fromPartial({ weekday, direction, stopId, stopName: stopId, routeName: 'R', time: '07:20' });
    const lines = rideLines(texts, [
      ride(1, BusDirection.BUS_DIRECTION_HOME, 'a'),
      ride(1, BusDirection.BUS_DIRECTION_OUT, 'a'),
      ride(2, BusDirection.BUS_DIRECTION_OUT, 'a'),
      ride(3, BusDirection.BUS_DIRECTION_OUT, 'b'),
    ]);
    expect(lines).toEqual(['bus.ride.out Mo, Di|07:20|a|R', 'bus.ride.out Mi|07:20|b|R', 'bus.ride.home Mo|07:20|a|R']);
  });

  it('says what a change does to a ride', () => {
    const c = RideChange.fromPartial({
      weekday: 2,
      direction: BusDirection.BUS_DIRECTION_OUT,
      stopBefore: 'a',
      timeBefore: '07:20',
      schoolBefore: '07:50',
      fromDay: today,
    });
    expect(changeLine(texts, c, today)).toMatch(/^bus.affected.gone Di/);
    const moved = { ...c, stopAfter: 'a', timeAfter: '07:25', schoolAfter: '07:50' };
    expect(changeLine(texts, moved, today)).toMatch(/^bus.affected.moved Di/);
    // From another day on, and with the time at the school where it changes.
    expect(changeLine(texts, { ...moved, fromDay: { ...today, day: 18 } }, today)).toMatch(/^bus.when.from/);
    expect(changeLine(texts, { ...moved, schoolAfter: '07:55' }, today)).toContain('bus.affected.school');
  });
});
