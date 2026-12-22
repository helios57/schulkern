import { TimeGrid } from '../../../../gen/schulkern/core/v1/settings';
import { Offering } from '../../../../gen/schulkern/epochs/v1/offerings';

/**
 * The time grid the form of a new offering starts with (UJ-14.S40, REQ-CUST-ACAD-038): the one the teacher used last for this module,
 * else the one most of her students use, else one a class uses (the default grid when it is one, then the one with the most classes),
 * else the default grid. `mine` holds her offerings by epoch.
 */
export function startGrid(
  grids: readonly TimeGrid[],
  mine: readonly Offering[],
  moduleId: string,
  studentsGrid: string,
): string {
  const known = (id: string | undefined) => grids.find((g) => g.id === id);
  const last = moduleId ? mine.filter((o) => o.moduleId === moduleId && known(o.fields?.gridId)).at(-1) : undefined;
  const byClasses = [...grids]
    .filter((g) => g.classes.length > 0)
    .sort((a, b) => Number(b.isDefault) - Number(a.isDefault) || b.classes.length - a.classes.length)[0];
  const start = known(last?.fields?.gridId) ?? known(studentsGrid) ?? byClasses ?? grids.find((g) => g.isDefault);
  return (start ?? grids[0])?.id ?? '';
}

/** No class uses the grid, while another one is used: hardly any student sees an offering on it. Unknown without any class. */
export function unusedGrid(grids: readonly TimeGrid[], id: string): boolean {
  return grids.some((g) => g.classes.length > 0) && grids.some((g) => g.id === id && g.classes.length === 0);
}
