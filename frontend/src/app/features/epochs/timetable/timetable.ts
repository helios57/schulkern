import { GetTimetableResponse, TimetableSlot } from '../../../../gen/schulkern/epochs/v1/timetable';
import { Offering } from '../../../../gen/schulkern/epochs/v1/offerings';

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
