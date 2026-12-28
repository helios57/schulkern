import { CoachingAppointment } from '../../../../gen/schulkern/epochs/v1/coaching';
import { Offering } from '../../../../gen/schulkern/epochs/v1/offerings';
import { GridWindow } from '../../../../gen/schulkern/epochs/v1/plans';
import type { I18n } from '../../../core/i18n/i18n';
import { placedIn } from '../coaching/coaching';
import { gridLines, isOwnTime, overlaps } from '../plan/plan';

/** A time window of one weekday with the teacher's offerings that cover it. */
export interface WeekCell {
  window: GridWindow;
  /** The CSS grid row of the window: the lines of the windows and extra windows that show. */
  line: number;
  offerings: Offering[];
  /** The coaching appointments of the teacher that stand in this window (slice 2F.9d). */
  coaching: CoachingAppointment[];
}

/**
 * The cells of one weekday of the teacher's week that have something to show: a window with at least one of
 * her offerings (an offering over two windows appears in both) or a fixed block. A window she teaches
 * nothing in is left out; a window with one of her coaching appointments stays. `windows` holds the extra windows too, each of
 * which has something of hers (UJ-16.S72).
 */
export function weekCells(
  windows: readonly GridWindow[],
  offerings: readonly Offering[],
  weekday: number,
  coaching: readonly CoachingAppointment[] = [],
): WeekCell[] {
  const line = gridLines(windows);
  return windows
    .filter((w) => w.weekday === weekday)
    .sort((a, b) => a.row - b.row)
    .map((window) => ({
      window,
      line: line(window),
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

/** The participants of an offering as the row says them: "11 von 12" with a maximum, else "11"; with places asked for "0 von 10, 7 angefragt". */
export function peopleText(o: Offering, i18n: Pick<I18n, 't'>): string {
  const max = o.fields?.maxParticipants ?? 0;
  const text = max > 0 ? i18n.t('epochs.week.people.of', { n: o.enrolled, max }) : String(o.enrolled);
  return o.requested > 0 ? `${text}, ${i18n.t('epochs.week.people.requested', { n: o.requested })}` : text;
}
