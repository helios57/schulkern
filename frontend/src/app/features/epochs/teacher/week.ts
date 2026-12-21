import { CoachingAppointment } from '../../../../gen/schulkern/epochs/v1/coaching';
import { Offering } from '../../../../gen/schulkern/epochs/v1/offerings';
import { GridWindow } from '../../../../gen/schulkern/epochs/v1/plans';
import { placedIn } from '../coaching/coaching';
import { isOwnTime, overlaps } from '../plan/plan';

/** A time window of one weekday with the teacher's offerings that cover it. */
export interface WeekCell {
  window: GridWindow;
  offerings: Offering[];
  /** The coaching appointments of the teacher that stand in this window (slice 2F.9d). */
  coaching: CoachingAppointment[];
}

/**
 * The cells of one weekday of the teacher's week that have something to show: a window with at least one of
 * her offerings (an offering over two windows appears in both) or a fixed block. A window she teaches
 * nothing in is left out; a window with one of her coaching appointments stays.
 */
export function weekCells(
  windows: readonly GridWindow[],
  offerings: readonly Offering[],
  weekday: number,
  coaching: readonly CoachingAppointment[] = [],
): WeekCell[] {
  return windows
    .filter((w) => w.weekday === weekday)
    .map((window) => ({
      window,
      offerings: offerings.filter(
        (o) =>
          !!o.fields &&
          !o.fields.noFixedTime &&
          o.fields.weekday === weekday &&
          // An own time (also an offering of another grid) stands in every module window its real times overlap.
          (isOwnTime(o)
            ? !window.fixed && overlaps(o, window)
            : o.fields.firstWindow <= window.position && window.position <= o.fields.lastWindow),
      ),
      coaching: placedIn(coaching, weekday, window.startsAt, window.endsAt),
    }))
    .filter((c) => c.window.fixed || c.offerings.length > 0 || c.coaching.length > 0);
}

/** The participants of an offering as the row says them: "11 von 12" with a maximum, else "11". */
export function peopleText(o: Offering, of: (n: number, max: number) => string): string {
  const max = o.fields?.maxParticipants ?? 0;
  return max > 0 ? of(o.enrolled, max) : String(o.enrolled);
}
