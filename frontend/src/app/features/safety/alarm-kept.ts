import {
  Evacuation,
  EvacuationMark,
  EvacuationPerson,
  EvacuationWho,
  GetEvacuationResponse,
} from '../../../gen/schulkern/safety/v1/evacuation';

/** "Julia W." of "Julia Widmer". */
export function short(name: string): string {
  const words = name.trim().split(/\s+/);
  return words.length < 2 ? words[0]! : `${words[0]} ${words.at(-1)!.slice(0, 1)}.`;
}

/**
 * The list of an alarm as it may outlive the page (ADR-13, features/safety/alarm-store.ts): first name and initial, class or level, site, group, state and who
 * ticked. Never a full last name, why somebody is not there, what a visit is about, or whom to ask because a pickup restriction holds back the numbers.
 */
export function toKeep(answer: GetEvacuationResponse): GetEvacuationResponse {
  const e = answer.evacuation!;
  return GetEvacuationResponse.fromPartial({
    evacuation: Evacuation.fromPartial({
      id: e.id,
      kind: e.kind,
      site: e.site,
      day: e.day,
      since: e.since,
      quiet: e.quiet,
      quietInSeconds: e.quietInSeconds,
      lastSign: e.lastSign,
      mine: e.mine,
    }),
    people: answer.people.map((p) => {
      const visitor = p.who === EvacuationWho.EVACUATION_WHO_VISITOR;
      // Where two would read alike, the list of the school has the whole name.
      const name = !visitor && p.name === p.fullName ? short(p.fullName) : p.name;
      return EvacuationPerson.fromPartial({
        id: p.id,
        name,
        fullName: name,
        className: p.className,
        who: p.who,
        levelId: p.levelId,
        level: p.level,
        group: p.group,
        // Where else she is and until when; no other note, because one can be a reason.
        ...(p.site && { site: p.site, note: p.note, from: p.from, until: p.until }),
        state: p.state,
        ticks: p.ticks.map((t) => ({ ...t, by: short(t.by) })),
        hint: p.hint,
        missed: p.missed,
      });
    }),
    levels: answer.levels,
    unknown: answer.unknown,
    school: answer.school,
    dayUntil: answer.dayUntil,
    reopened: answer.reopened,
    counting: answer.counting,
    noNumbers: answer.noNumbers,
    me: short(answer.me),
    comingFrom: answer.comingFrom,
    clock: answer.clock,
  });
}

/** A tick as it may outlive the page: of a visitor who was typed in the initial alone, as the school keeps her. */
export const markToKeep = (m: EvacuationMark): EvacuationMark => ({ ...m, lastName: m.lastName.slice(0, 1) });
