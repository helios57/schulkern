import { BusRoute, BusTimetable, KnownStop } from '../../../gen/schulkern/bus/v1/routes';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { parseTime } from '../../core/format/weekdays';
import type { I18nKey } from '../../core/i18n/i18n';
import { numericDate, parseDate } from '../../core/people/labels';
import { iso } from './days';

/** A stop as the form holds it; `row` keeps the inputs of a stop together while it moves. */
export interface StopDraft {
  row: number;
  id: string;
  name: string;
  out: string;
  home: string;
  /** Another stop than the one the line had under this name. */
  fresh?: boolean;
}

/** A line with one of its timetables as the form holds it: the numbers, times and days as typed. */
export interface RouteDraft {
  id: string;
  version: bigint;
  name: string;
  seats: string;
  driver: string;
  siteId: string;
  /** From which day on the stops and times hold. */
  from: string;
  /** The first day of the timetable as opened, when it is still to come. */
  opened?: LocalDate;
  /** What begins later is dropped. */
  endLater: boolean;
  outDays: readonly number[];
  arrives: string;
  homeDays: readonly number[];
  departs: string;
  stops: readonly StopDraft[];
}

/** What is wrong, by field; a stop's by its place in the list. */
export interface RouteErrors {
  name?: I18nKey;
  seats?: I18nKey;
  from?: I18nKey;
  days?: I18nKey;
  arrives?: I18nKey;
  departs?: I18nKey;
  stops?: I18nKey;
  stopName: Readonly<Record<number, I18nKey>>;
  stopTime: Readonly<Record<number, I18nKey>>;
}

const NO_ERRORS: RouteErrors = { stopName: {}, stopTime: {} };

/** The form of a line opens on one of its timetables: the one that holds, or one that is still to come. */
export function routeDraft(today: LocalDate, r?: BusRoute, t: BusTimetable | undefined = r?.timetables[0]): RouteDraft {
  const later = t?.fromDay && iso(t.fromDay) > iso(today) ? t.fromDay : undefined;
  return {
    id: r?.id ?? '',
    version: r?.version ?? 0n,
    name: r?.name ?? '',
    seats: r?.seats ? String(r.seats) : '',
    driver: r?.driverUserId ?? '',
    siteId: r?.siteId ?? '',
    from: numericDate(later ?? today),
    opened: later,
    endLater: false,
    outDays: t?.outWeekdays ?? [1, 2, 3, 4, 5],
    arrives: t?.arrivesAt ?? '',
    homeDays: t?.homeWeekdays ?? [1, 2, 3, 4, 5],
    departs: t?.departsAt ?? '',
    stops: (t?.stops ?? []).map((s, row) => ({ row, id: s.id, name: s.name, out: s.outTime, home: s.homeTime })),
  };
}

/** The list with one stop more at its end. */
export function withStop(stops: readonly StopDraft[]): StopDraft[] {
  return [...stops, { row: Math.max(-1, ...stops.map((s) => s.row)) + 1, id: '', name: '', out: '', home: '' }];
}

/**
 * The stop that the line has or had under the name of a new one, in one of its directions: the same stop, so the rides that were agreed there
 * come back with it. Undefined when the draft holds it already or somebody has said that the new one is another stop.
 */
export function knownAs(d: RouteDraft, s: StopDraft, known: readonly KnownStop[]): KnownStop | undefined {
  const name = s.name.trim().toLocaleLowerCase('de-CH');
  if (s.id || s.fresh || !name) return undefined;
  return known.find(
    (k) =>
      k.name.toLocaleLowerCase('de-CH') === name &&
      !d.stops.some((o) => o.id === k.id) &&
      ((k.out && d.outDays.length > 0 && s.out.trim() !== '') ||
        (k.home && d.homeDays.length > 0 && s.home.trim() !== '')),
  );
}

/** The list with the stop at `from` moved by one place. */
export function moved(stops: readonly StopDraft[], from: number, by: -1 | 1): StopDraft[] {
  const out = [...stops];
  const [s] = out.splice(from, 1);
  if (s) out.splice(from + by, 0, s);
  return out;
}

/**
 * What is entered for later than the draft: the timetables that begin then, and the last day of the line; `replaced` is another prepared
 * timetable that begins on the same day, whose place the draft takes.
 */
export function laterOf(d: RouteDraft, r?: BusRoute): { from: LocalDate[]; last?: LocalDate; replaced?: LocalDate } {
  const from = parseDate(d.from);
  const list = (r?.timetables ?? []).filter((t) => t.fromDay);
  const later = list.filter(
    (t) => from && iso(t.fromDay!) > iso(from) && !(d.opened && iso(t.fromDay!) === iso(d.opened)),
  );
  const opened =
    r?.timetables.find((t) => t.fromDay && d.opened && iso(t.fromDay) === iso(d.opened)) ?? r?.timetables[0];
  const replaced = list.find((t) => t !== opened && from && iso(t.fromDay!) === iso(from))?.fromDay;
  return { from: later.map((t) => t.fromDay!), last: list.at(-1)?.lastDay, ...(replaced ? { replaced } : {}) };
}

/** The line to save, or what is wrong with the form. A direction without a weekday has no times. */
export function checkRoute(
  d: RouteDraft,
  today: LocalDate,
  known: readonly KnownStop[] = [],
): { route?: BusRoute; errors: RouteErrors } {
  const stopName: Record<number, I18nKey> = {};
  const stopTime: Record<number, I18nKey> = {};
  const errors: RouteErrors = { stopName, stopTime };
  const seats = d.seats.trim() === '' ? 0 : Number(d.seats.trim());
  if (d.name.trim() === '') errors.name = 'bus.error.name';
  if (!Number.isInteger(seats) || seats < 0 || seats > 200 || (d.seats.trim() !== '' && seats === 0))
    errors.seats = 'bus.error.seats';
  const fromDay = parseDate(d.from);
  if (!fromDay) errors.from = 'bus.error.day';
  else if (iso(fromDay) < iso(today)) errors.from = 'bus.error.dayPast';
  const out = d.outDays.length > 0;
  const home = d.homeDays.length > 0;
  if (!out && !home) errors.days = 'bus.error.days';
  const arrivesAt = parseTime(d.arrives);
  const departsAt = parseTime(d.departs);
  if (out && !arrivesAt) errors.arrives = 'bus.error.time';
  if (home && !departsAt) errors.departs = 'bus.error.time';
  if (d.stops.length === 0) errors.stops = 'bus.error.stops';
  const stops = d.stops.map((s, i) => {
    if (s.name.trim() === '') stopName[i] = 'bus.error.stopName';
    else if (knownAs(d, s, known)) stopName[i] = 'bus.error.stopKnown';
    const outTime = out && s.out.trim() ? parseTime(s.out) : '';
    const homeTime = home && s.home.trim() ? parseTime(s.home) : '';
    if (outTime === undefined || homeTime === undefined) stopTime[i] = 'bus.error.time';
    else if (!outTime && !homeTime) stopTime[i] = 'bus.error.noTime';
    else if (outTime && arrivesAt && outTime >= arrivesAt) stopTime[i] = 'bus.error.beforeArrival';
    else if (homeTime && departsAt && homeTime <= departsAt) stopTime[i] = 'bus.error.afterDeparture';
    return { id: s.id, name: s.name.trim(), outTime: outTime ?? '', homeTime: homeTime ?? '', fresh: !!s.fresh };
  });
  if (stops.length > 0 && Object.keys(stopTime).length === 0) {
    if (out && stops.every((s) => !s.outTime)) stopTime[0] = 'bus.error.noTimeOut';
    else if (home && stops.every((s) => !s.homeTime)) stopTime[0] = 'bus.error.noTimeHome';
  }
  if (Object.keys(errors).length > 2 || Object.keys(stopName).length > 0 || Object.keys(stopTime).length > 0)
    return { errors };
  return {
    errors: NO_ERRORS,
    route: BusRoute.fromPartial({
      id: d.id,
      version: d.version,
      name: d.name.trim(),
      seats,
      driverUserId: d.driver,
      siteId: d.siteId,
      timetables: [
        {
          fromDay,
          outWeekdays: [...d.outDays],
          arrivesAt: out ? arrivesAt : '',
          homeWeekdays: [...d.homeDays],
          departsAt: home ? departsAt : '',
          stops,
        },
      ],
    }),
  };
}
