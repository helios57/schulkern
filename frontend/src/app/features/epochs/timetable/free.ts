import { FreeHint, FreeStudent, ListFreeStudentsResponse } from '../../../../gen/schulkern/epochs/v1/timetable';

/** Who is free in each time window (wish 440; REQ-CUST-ACAD-089; UJ-02.S114, S115): the count and the names are the same list. */

/** What the list is narrowed to; empty for all. */
export interface FreeFilter {
  site: string;
  level: string;
  coach: string;
}

export const ALL_FREE: FreeFilter = { site: '', level: '', coach: '' };

/** A free student with the offerings of that time she waits for or was rejected in. */
export interface FreePerson {
  student: FreeStudent;
  hints: readonly FreeHint[];
}

/** Who is free by window ("2.4": Tuesday, the fourth), narrowed by the filter. */
export function freeByWindow(
  answer: ListFreeStudentsResponse,
  filter: FreeFilter,
): ReadonlyMap<string, readonly FreePerson[]> {
  const shown = (s: FreeStudent) =>
    (!filter.site || s.siteId === filter.site) &&
    (!filter.level || s.levelId === filter.level) &&
    (!filter.coach || s.coachUserId === filter.coach);
  return new Map(
    answer.windows.map((w) => [
      `${w.weekday}.${w.position}`,
      w.free
        .map((f) => ({ student: answer.students[f.student]!, hints: f.hints }))
        .filter((p) => p.student && shown(p.student)),
    ]),
  );
}

/** The coaches of the students, by name, to filter by. */
export function coachesOf(answer: ListFreeStudentsResponse): { id: string; name: string }[] {
  const byId = new Map(answer.students.filter((s) => s.coachUserId).map((s) => [s.coachUserId, s.coachName]));
  return [...byId].map(([id, name]) => ({ id, name })).sort((a, b) => a.name.localeCompare(b.name));
}
