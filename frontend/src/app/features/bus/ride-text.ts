import { BusDirection, OverSeats, RideChange, StudentRide } from '../../../gen/schulkern/bus/v1/routes';
import { weekdayList, weekdayName } from '../../core/format/weekdays';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import type { I18n } from '../../core/i18n/i18n';
import { whenText } from './days';

interface Texts {
  t: I18n['t'];
  locale: () => string;
}

/** The rides of a week by stop: "Mo, Di hin 07:20 ab Hofmatt (Route Nord)", the way out first; one that no trip makes on these days says so,
 * and whether its line runs at all (`lines`: those in use). */
export function rideLines(i18n: Texts, rides: readonly StudentRide[], lines?: ReadonlySet<string>): string[] {
  const byStop = new Map<string, { ride: StudentRide; days: number[] }>();
  const out = [...rides].sort((a, b) => a.direction - b.direction || a.weekday - b.weekday);
  for (const ride of out) {
    const key = `${ride.direction} ${ride.stopId} ${ride.time}`;
    const line = byStop.get(key) ?? { ride, days: [] };
    line.days.push(ride.weekday);
    byStop.set(key, line);
  }
  const pattern = (r: StudentRide) => {
    const out = r.direction === BusDirection.BUS_DIRECTION_OUT;
    if (r.time) return out ? 'bus.ride.out' : 'bus.ride.home';
    if (lines && !lines.has(r.routeId)) return out ? 'bus.ride.out.ended' : 'bus.ride.home.ended';
    return out ? 'bus.ride.out.none' : 'bus.ride.home.none';
  };
  return [...byStop.values()].map(({ ride, days }) =>
    i18n.t(pattern(ride), {
      days: weekdayList(days, i18n.locale()),
      time: ride.time,
      stop: ride.stopName,
      route: ride.routeName,
    }),
  );
}

/** "Route Nord, Do hin: 2 Kinder, Plätze: 1" */
export function overLine(i18n: Texts, o: OverSeats): string {
  return i18n.t('bus.over.line', {
    route: o.routeName,
    day: weekdayName(o.weekday, i18n.locale(), 'short'),
    way: i18n.t(o.direction === BusDirection.BUS_DIRECTION_OUT ? 'bus.way.out' : 'bus.way.home'),
    riders: o.riders,
    seats: o.seats,
  });
}

/** "Ab 18.01.2027: Di hin: 07:28 Dorfplatz → 07:30 Dorfplatz", or "Di hin: 07:20 Hofmatt fällt weg"; the time at the school where it changes. */
export function changeLine(i18n: Texts, c: RideChange, today: LocalDate): string {
  const school = (time: string) =>
    c.stopAfter !== '' && c.schoolBefore !== c.schoolAfter ? `, ${i18n.t('bus.affected.school', { time })}` : '';
  const params = {
    day: weekdayName(c.weekday, i18n.locale(), 'short'),
    way: i18n.t(c.direction === BusDirection.BUS_DIRECTION_OUT ? 'bus.way.out' : 'bus.way.home'),
    before: `${c.timeBefore} ${c.stopBefore}${school(c.schoolBefore)}`,
    after: `${c.timeAfter} ${c.stopAfter}${school(c.schoolAfter)}`,
  };
  const key =
    c.stopAfter === '' ? 'bus.affected.gone' : c.stopBefore === '' ? 'bus.affected.added' : 'bus.affected.moved';
  const says = i18n.t(key, params);
  return [whenText(i18n, c, today), says].filter(Boolean).join(' ');
}
