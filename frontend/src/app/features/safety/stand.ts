import {
  EvacuationGroup,
  EvacuationMark,
  EvacuationPerson,
  EvacuationState,
  EvacuationTick,
  EvacuationWho,
} from '../../../gen/schulkern/safety/v1/evacuation';

/** A tick as it counts: from the server, or one that this device has not sent yet. */
export interface Said extends EvacuationTick {
  replaces?: readonly string[];
}

/**
 * What the ticks say together, whatever order they came in: those that no other one has replaced count, and where they differ PRESENT goes before
 * MISSING, that before NOT_HERE, and that before OPEN. The server has the same rule (backend/internal/domain/safety/stand.go) with the same table of
 * cases; here it holds for the ticks that wait on the device.
 */
export function stand(ticks: readonly Said[]): { state: EvacuationState; heads: Said[] } {
  const replaced = new Set(ticks.flatMap((t) => (t.replaces ?? []).filter((id) => id !== t.id)));
  const heads = ticks.filter((t) => !replaced.has(t.id));
  const state = heads.reduce<EvacuationState>(
    (best, t) => Math.min(best, t.state),
    EvacuationState.EVACUATION_STATE_OPEN,
  );
  return { state, heads };
}

/** A tick that this device has made, with what the list shows of it. */
export interface Own {
  mark: EvacuationMark;
  clock: string;
}

/**
 * The people of an alarm with the ticks of this device on top of what the server said last. Somebody who was not on the list stands there from
 * `everybody` (the school), or by the name that was typed in.
 */
export function withOwn(
  people: readonly EvacuationPerson[],
  own: readonly Own[],
  me: string,
  everybody: readonly EvacuationPerson[],
): EvacuationPerson[] {
  if (own.length === 0) return [...people];
  const out = [...people];
  const of = new Map<string, Own[]>();
  for (const o of own) of.set(o.mark.personId, [...(of.get(o.mark.personId) ?? []), o]);
  for (const [id, list] of of) {
    let at = out.findIndex((p) => p.id === id);
    if (at < 0) at = out.push(added(list[0]!.mark, everybody)) - 1;
    const p = out[at]!;
    const known = new Set(p.ticks.map((t) => t.id));
    const said: Said[] = list
      .filter((o) => !known.has(o.mark.id))
      .map(({ mark, clock }) => ({ id: mark.id, state: mark.state, by: me, clock, replaces: mark.replaces }));
    const { state, heads } = stand([...p.ticks, ...said]);
    out[at] = { ...p, state, ticks: heads.map(({ id, state, by, clock }) => ({ id, state, by, clock })) };
  }
  return out.filter(shown);
}

/** Whoever was added and taken back stands on no list, unless she is missing or was seen after the end. */
const shown = (p: EvacuationPerson) =>
  p.group !== EvacuationGroup.EVACUATION_GROUP_ADDED ||
  !!p.late ||
  p.state === EvacuationState.EVACUATION_STATE_PRESENT ||
  missing(p);

function added(mark: EvacuationMark, everybody: readonly EvacuationPerson[]): EvacuationPerson {
  const known = everybody.find((p) => p.id === mark.personId);
  const group = EvacuationGroup.EVACUATION_GROUP_ADDED;
  if (known) return { ...known, group, site: '', ticks: [] };
  const name = `${mark.firstName} ${mark.lastName.slice(0, 1)}${mark.lastName ? '.' : ''}`.trim();
  return EvacuationPerson.fromPartial({
    id: mark.personId,
    name,
    fullName: name,
    who: EvacuationWho.EVACUATION_WHO_VISITOR,
    group,
    state: EvacuationState.EVACUATION_STATE_OPEN,
  });
}

/**
 * Somebody says that she is missing, or nobody has ticked her although she was expected, was there in the drill before the emergency (hint: she can be back
 * in the house) or was said to be missing in it, wherever she stands on the list.
 */
export const missing = (p: EvacuationPerson): boolean =>
  p.state === EvacuationState.EVACUATION_STATE_MISSING ||
  (p.state === EvacuationState.EVACUATION_STATE_OPEN &&
    (p.group === EvacuationGroup.EVACUATION_GROUP_EXPECTED || p.hint !== '' || p.missed));

/** She had just left or was about to come, and nobody has said anything about her. */
export const unsettled = (p: EvacuationPerson): boolean =>
  (p.group === EvacuationGroup.EVACUATION_GROUP_JUST_LEFT ||
    p.group === EvacuationGroup.EVACUATION_GROUP_ABOUT_TO_COME) &&
  p.state === EvacuationState.EVACUATION_STATE_OPEN &&
  p.hint === '' &&
  !p.missed;

/** How many children, adults and visitors. */
export function countWho(people: readonly EvacuationPerson[]): { children: number; adults: number; visits: number } {
  const n = (who: EvacuationWho) => people.filter((p) => p.who === who).length;
  return {
    children: n(EvacuationWho.EVACUATION_WHO_CHILD),
    adults: n(EvacuationWho.EVACUATION_WHO_ADULT),
    visits: n(EvacuationWho.EVACUATION_WHO_VISITOR),
  };
}
