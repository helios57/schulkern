import { EnrolmentStatus } from '../../../../gen/schulkern/epochs/v1/plans';
import { GetTimetableResponse, TimetableSlot } from '../../../../gen/schulkern/epochs/v1/timetable';
import { Offering } from '../../../../gen/schulkern/epochs/v1/offerings';
import type { I18nKey } from '../../../core/i18n/i18n';

/** The timetable of all offerings of an epoch (wish 356; REQ-CUST-ACAD-059; UJ-16.S67, UJ-15.S58). */

/** A window of a weekday with its offerings in the server's order. */
export interface TimetableCell {
  slot: TimetableSlot;
  offerings: readonly Offering[];
}

/** The windows of a weekday (1 Monday … 5 Friday) in the order of the day, the extra ones (position 0) among them. */
export function cellsOf(t: GetTimetableResponse, weekday: number): TimetableCell[] {
  const byId = new Map(t.offerings.map((o) => [o.id, o]));
  return t.slots
    .filter((s) => s.weekday === weekday)
    .map((slot) => ({ slot, offerings: slot.offeringIds.map((id) => byId.get(id)).filter((o): o is Offering => !!o) }));
}

/** The offerings that stand in no window: those without a fixed time. */
export function unplacedOf(t: GetTimetableResponse): Offering[] {
  const ids = new Set(t.unplacedOfferingIds);
  return t.offerings.filter((o) => ids.has(o.id));
}

/** The first weekday that has offerings, 1 without any: the day a phone opens on. */
export function firstDay(t: GetTimetableResponse): number {
  return t.slots.find((s) => s.offeringIds.length > 0)?.weekday ?? 1;
}

/** How the student's own enrolment shows in an offering: the word in the field, its sign, and the sentence of the detail. */
export interface Mark {
  word: I18nKey;
  icon: 'check' | 'hourglass';
  /** The sentence said to herself, and about a child (`{name}`). */
  own: I18nKey;
  child: I18nKey;
}

const mark = (word: Mark['word'], icon: Mark['icon'], own: I18nKey, child: I18nKey): Mark => ({
  word,
  icon,
  own,
  child,
});

/** The marks of the student whose timetable it is, by offering (issue #430; REQ-CUST-ACAD-087); none in the view of the staff. */
export function marksOf(t: GetTimetableResponse): ReadonlyMap<string, Mark> {
  const marks = new Map<string, Mark>();
  for (const e of t.enrolments) {
    switch (e.status) {
      case EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED:
        marks.set(
          e.offeringId,
          e.trial
            ? mark('plan.trial', 'check', 'plan.timetable.mine.trial', 'plan.timetable.child.trial')
            : mark('plan.timetable.mark.in', 'check', 'plan.timetable.mine.in', 'plan.timetable.child.in'),
        );
        break;
      case EnrolmentStatus.ENROLMENT_STATUS_PENDING:
        marks.set(
          e.offeringId,
          mark('plan.timetable.mark.waits', 'hourglass', 'plan.timetable.mine.pending', 'plan.timetable.child.pending'),
        );
        break;
      case EnrolmentStatus.ENROLMENT_STATUS_REQUESTED:
        marks.set(
          e.offeringId,
          mark('plan.timetable.mark.waits', 'hourglass', 'plan.timetable.mine.asked', 'plan.timetable.child.asked'),
        );
        break;
      case EnrolmentStatus.ENROLMENT_STATUS_WAITLISTED:
        marks.set(
          e.offeringId,
          mark('plan.timetable.mark.waits', 'hourglass', 'plan.timetable.mine.listed', 'plan.timetable.child.listed'),
        );
        break;
    }
  }
  return marks;
}
