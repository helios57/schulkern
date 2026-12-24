import {
  BusDirection,
  BusRider,
  BusRoute,
  BusTimetable,
  RideWeek,
  SchoolYear,
  StudentRide,
} from '../../../gen/schulkern/bus/v1/routes';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { WEEKDAYS } from '../../core/format/weekdays';
import type { I18nKey } from '../../core/i18n/i18n';
import { numericDate, parseDate } from '../../core/people/labels';
import { iso, plusDays } from './days';

const OUT = BusDirection.BUS_DIRECTION_OUT;
const HOME = BusDirection.BUS_DIRECTION_HOME;

/** The week of a child as the form holds it: a stop per weekday and direction, '' for no ride. */
export interface RiderDraft {
  id: string;
  name: string;
  version: bigint;
  from: string;
  last: string;
  /** "1-1" (weekday, direction) → the stop. */
  stops: Readonly<Record<string, string>>;
  /** The rides as opened: one that the bus does not make on these days stays agreed until somebody chooses another. */
  opened: readonly StudentRide[];
  /** The last day as opened. */
  openedLast: string;
  /** The week is that of the last school year: nothing of it is agreed for this one yet. */
  lastYear: boolean;
  /** What is entered for later ends too. */
  endLater: boolean;
  reason: string;
  message: string;
}

export const cell = (weekday: number, direction: BusDirection) => `${weekday}-${direction}`;

/** The week that holds on the day. */
export function weekOn(weeks: readonly RideWeek[], day: LocalDate): RideWeek | undefined {
  return weeks.find((w) => (!w.fromDay || iso(w.fromDay) <= iso(day)) && (!w.lastDay || iso(w.lastDay) >= iso(day)));
}

/**
 * What stays although the week of the form is saved, as the server keeps it: behind a last day whatever is entered for the days after it, and
 * without one the weeks that begin later.
 */
export function laterWeeks(weeks: readonly RideWeek[], from: LocalDate, last?: LocalDate): RideWeek[] {
  if (!last) return weeks.filter((w) => w.fromDay && iso(w.fromDay) > iso(from));
  const next = plusDays(last, 1);
  return weeks
    .filter((w) => !w.lastDay || iso(w.lastDay) >= iso(next))
    .map((w) => (w.fromDay && iso(w.fromDay) > iso(next) ? w : { ...w, fromDay: next }));
}

/** The last day of the school year in which the day lies, or of the next one: up to it a week without a last day holds. */
export function yearEnd(years: readonly SchoolYear[], day: LocalDate): LocalDate | undefined {
  return years.find((y) => y.lastDay && iso(y.lastDay) >= iso(day))?.lastDay;
}

/** What the form holds of a week: its stops, and its last day; an open one has none of its own. */
function held(week: RideWeek | undefined): Pick<RiderDraft, 'last' | 'openedLast' | 'opened' | 'stops'> {
  const opened = week?.rides ?? [];
  const last = week && !week.open ? numericDate(week.lastDay) : '';
  return {
    last,
    openedLast: last,
    opened,
    stops: Object.fromEntries(opened.map((x) => [cell(x.weekday, x.direction), x.stopId])),
  };
}

/**
 * The form on a day: the week that holds then, from that day on, so saving it unchanged changes nothing. The oracle of the server
 * (backend/internal/domain/bus/form_test.go, `opened`) opens weeks by the same rule, and rider-form.cases.json holds both to it.
 */
export function openOn(r: BusRider, day: LocalDate): RiderDraft {
  return {
    id: r.studentId,
    name: r.studentName,
    version: r.version,
    from: numericDate(day),
    ...held(weekOn(r.weeks, day)),
    lastYear: false,
    endLater: false,
    reason: '',
    message: '',
  };
}

/** The form opens on the week that holds today, else on the next one; while nothing is entered for this school year, on what she rode at the end of the last one. */
export function riderDraft(r: BusRider, today: LocalDate): RiderDraft {
  const next = weekOn(r.weeks, today) ?? r.weeks[0];
  const from = (week?: RideWeek) => (week?.fromDay && iso(week.fromDay) > iso(today) ? week.fromDay : today);
  if (next || !r.lastYear) return openOn(r, from(next));
  return { ...openOn(r, from(r.lastYear)), ...held(r.lastYear), lastYear: true };
}

/** Whether the week in the form is another one than the one that was opened. */
export function changed(d: RiderDraft): boolean {
  const filled = Object.values(d.stops).filter((stop) => stop !== '');
  return (
    d.last !== d.openedLast ||
    filled.length !== d.opened.length ||
    d.opened.some((x) => d.stops[cell(x.weekday, x.direction)] !== x.stopId)
  );
}

/** Another first day: a week in which nobody has changed anything yet gives way to the one that holds on that day; what was chosen stays. */
export function moveTo(d: RiderDraft, r: BusRider | undefined, from: string): RiderDraft {
  const day = parseDate(from);
  if (!r || !day || d.lastYear || changed(d)) return { ...d, from };
  return { ...d, ...held(weekOn(r.weeks, day)), from };
}

export interface StopChoice {
  stopId: string;
  route: string;
  stop: string;
  time: string;
}

/** The timetables of the lines on a day, for a line that starts later its first one. */
export function tablesOn(routes: readonly BusRoute[], day: LocalDate): { route: string; table: BusTimetable }[] {
  return routes.flatMap((r) => {
    const table = r.timetables.find((t) => !t.lastDay || iso(t.lastDay) >= iso(day));
    return table ? [{ route: r.name, table }] : [];
  });
}

/** The stops a child can take on the weekday in the direction, by line and time. */
export function choices(
  tables: readonly { route: string; table: BusTimetable }[],
  weekday: number,
  direction: BusDirection,
): StopChoice[] {
  return tables
    .filter((r) => (direction === OUT ? r.table.outWeekdays : r.table.homeWeekdays).includes(weekday))
    .flatMap((r) =>
      r.table.stops
        .map((s) => ({ stopId: s.id, route: r.route, stop: s.name, time: direction === OUT ? s.outTime : s.homeTime }))
        .filter((c) => c.time !== '')
        .sort((a, b) => a.time.localeCompare(b.time)),
    );
}

/** The rides with the time at which the bus stops there on these days; without one where no trip makes the ride. */
export function timed(rides: readonly StudentRide[], tables: Parameters<typeof choices>[0]): StudentRide[] {
  return rides.map((r) => ({
    ...r,
    time: choices(tables, r.weekday, r.direction).find((c) => c.stopId === r.stopId)?.time ?? '',
  }));
}

/** The ride as opened that is chosen still, although no trip makes it on the day of the form. */
export function unserved(
  d: RiderDraft,
  routes: Parameters<typeof choices>[0],
  weekday: number,
  direction: BusDirection,
): StudentRide | undefined {
  const stopId = d.stops[cell(weekday, direction)];
  if (!stopId || choices(routes, weekday, direction).some((c) => c.stopId === stopId)) return undefined;
  return d.opened.find((r) => r.weekday === weekday && r.direction === direction && r.stopId === stopId);
}

/**
 * The rides of last year whose stop no line serves any more on the days of the form: nothing of them is agreed for this year, so each is chosen
 * anew or left out before the week is saved.
 */
export function mustChoose(
  d: RiderDraft,
  routes: readonly BusRoute[],
  from: LocalDate,
  weekday: number,
  direction: BusDirection,
): boolean {
  const stopId = d.stops[cell(weekday, direction)];
  if (!d.lastYear || !stopId) return false;
  const tables = routes.flatMap((r) =>
    r.timetables.filter((t) => !t.lastDay || iso(t.lastDay) >= iso(from)).map((table) => ({ route: r.name, table })),
  );
  return !choices(tables, weekday, direction).some((c) => c.stopId === stopId);
}

/** The rides of the draft: the stops that are served, and what is agreed already. Any other stop is left out. */
export function draftRides(d: RiderDraft, routes: Parameters<typeof choices>[0]): StudentRide[] {
  return WEEKDAYS.flatMap((weekday) =>
    [OUT, HOME]
      .filter((direction) => {
        const stopId = d.stops[cell(weekday, direction)];
        if (!stopId) return false;
        return (
          choices(routes, weekday, direction).some((c) => c.stopId === stopId) ||
          !!unserved(d, routes, weekday, direction)
        );
      })
      .map((direction) => StudentRide.fromPartial({ weekday, direction, stopId: d.stops[cell(weekday, direction)] })),
  );
}

/** Takes the way of a weekday for every weekday on which the same stop is served. */
export function everyDay(
  d: RiderDraft,
  routes: Parameters<typeof choices>[0],
  weekday: number,
): Record<string, string> {
  const stops = { ...d.stops };
  for (const direction of [OUT, HOME]) {
    const stopId = d.stops[cell(weekday, direction)] ?? '';
    for (const day of WEEKDAYS) {
      if (stopId === '' || choices(routes, day, direction).some((c) => c.stopId === stopId))
        stops[cell(day, direction)] = stopId;
    }
  }
  return stops;
}

export interface RiderErrors {
  from?: I18nKey;
  last?: I18nKey;
}

/** The days of the draft, or what is wrong with them. */
export function checkDays(
  d: RiderDraft,
  today: LocalDate,
): { from?: LocalDate; last?: LocalDate; errors: RiderErrors } {
  const from = parseDate(d.from);
  const last = d.last.trim() ? parseDate(d.last) : undefined;
  const errors: RiderErrors = {};
  if (!from) errors.from = 'bus.error.day';
  else if (iso(from) < iso(today)) errors.from = 'bus.error.dayPast';
  if (d.last.trim() && !last) errors.last = 'bus.error.day';
  else if (last && from && iso(last) < iso(from)) errors.last = 'bus.error.dayOrder';
  return { from, last, errors };
}
