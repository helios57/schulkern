import { TimeGrid } from '../../../../gen/schulkern/core/v1/settings';
import { ListMyOfferingsResponse } from '../../../../gen/schulkern/epochs/v1/catalog';

/** What the form knows of whoever will teach the offering. */
export type Start = Pick<ListMyOfferingsResponse, 'offerings' | 'teachers' | 'studentsGridId'>;

/**
 * The time grid the form of a new offering starts with (UJ-14.S40, REQ-CUST-ACAD-038): the one its teacher used last for this module,
 * else the one most of her students use, else one a class uses (the default grid when it is one, then the one with the most classes),
 * else the default grid. Of these the first that has the *Art* of the module (`withArt`: the grids that have it; none for a module
 * without one), so the offering takes it over. `teacherId` is the teacher the school admin offers for; empty for the caller, whose
 * offerings come by epoch.
 */
export function startGrid(
  grids: readonly TimeGrid[],
  mine: Start,
  moduleId: string,
  teacherId = '',
  withArt: ReadonlySet<string> = new Set(),
): string {
  const known = (id: string | undefined) => grids.find((g) => g.id === id);
  const other = teacherId ? mine.teachers.find((t) => t.userId === teacherId) : undefined;
  const last = teacherId
    ? other?.lastGrids.find((l) => l.moduleId === moduleId)?.gridId
    : mine.offerings.filter((o) => o.moduleId === moduleId && known(o.fields?.gridId)).at(-1)?.fields?.gridId;
  const byClasses = [...grids]
    .filter((g) => g.classes.length > 0)
    .sort((a, b) => Number(b.isDefault) - Number(a.isDefault) || b.classes.length - a.classes.length);
  const students = teacherId ? other?.studentsGridId : mine.studentsGridId;
  const order = [known(last), known(students), ...byClasses].filter((g) => !!g);
  const start = order.find((g) => withArt.has(g.id)) ?? order[0] ?? grids.find((g) => g.isDefault) ?? grids[0];
  return start?.id ?? '';
}

/** No class uses the grid, while another one is used: hardly any student sees an offering on it. Unknown without any class. */
export function unusedGrid(grids: readonly TimeGrid[], id: string): boolean {
  return grids.some((g) => g.classes.length > 0) && grids.some((g) => g.id === id && g.classes.length === 0);
}
