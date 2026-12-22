import type { ClassListChild } from '../../../gen/schulkern/core/v1/lists';
import { fold } from './phone-list';
import type { Place } from './place-filter';

/** What the class list can be searched in and sorted by (REQ-CUST-GOV-052; UJ-17.S125). */
export const SEARCHED = ['class', 'lastName', 'firstName', 'level', 'coach'] as const;
export type Searched = (typeof SEARCHED)[number];
export const SORTED = ['lastName', 'firstName', 'coach'] as const;
export type Sorted = (typeof SORTED)[number];

/** A class within a level, with the children the page shows. */
export interface ClassGroup {
  readonly key: string;
  readonly name: string;
  /** The site, '' while the list shows one site. */
  readonly site: string;
  readonly children: readonly ClassListChild[];
}

/** A level with its classes and its number of children. */
export interface LevelGroup {
  readonly id: string;
  readonly name: string;
  readonly count: number;
  readonly classes: readonly ClassGroup[];
}

const nameOf = (places: readonly Place[], id: string) => places.find((p) => p.id === id)?.name ?? '';

/** The children whom the search finds: every word stands in the column, or somewhere in all of them. */
export function foundChildren(
  children: readonly ClassListChild[],
  text: string,
  column: Searched | '',
  levels: readonly Place[],
): readonly ClassListChild[] {
  const words = fold(text).split(' ').filter(Boolean);
  if (words.length === 0) return children;
  return children.filter((c) => {
    const texts: Record<Searched, string> = {
      class: c.className,
      lastName: c.lastName,
      firstName: c.firstName,
      level: nameOf(levels, c.levelId),
      coach: c.coachName,
    };
    const where = fold((column ? [texts[column]] : Object.values(texts)).join(' '));
    return words.every((w) => where.includes(w));
  });
}

/**
 * The children by level and class. The server sends them in the order of the levels and the classes, which stays; within a class they are sorted
 * by the column, whoever has nothing there last, then by name.
 */
export function levelGroups(
  children: readonly ClassListChild[],
  levels: readonly Place[],
  sites: readonly Place[],
  sort: Sorted,
  locale: string,
): LevelGroup[] {
  const by = new Intl.Collator(locale);
  const value = (c: ClassListChild) => (sort === 'coach' ? c.coachName : c[sort]);
  const out: {
    id: string;
    name: string;
    classes: { key: string; name: string; site: string; children: ClassListChild[] }[];
  }[] = [];
  for (const c of children) {
    let level = out.at(-1);
    if (level?.id !== c.levelId) out.push((level = { id: c.levelId, name: nameOf(levels, c.levelId), classes: [] }));
    let group = level!.classes.at(-1);
    if (group?.name !== c.className) {
      group = { key: `${c.levelId} ${c.className}`, name: c.className, site: nameOf(sites, c.siteId), children: [] };
      level!.classes.push(group);
    }
    group.children.push(c);
  }
  return out.map((l) => ({
    ...l,
    count: l.classes.reduce((n, g) => n + g.children.length, 0),
    classes: l.classes.map((g) => ({
      ...g,
      children: g.children.sort(
        (a, b) =>
          Number(!value(a)) - Number(!value(b)) ||
          by.compare(value(a), value(b)) ||
          by.compare(a.lastName, b.lastName) ||
          by.compare(a.firstName, b.firstName),
      ),
    })),
  }));
}
