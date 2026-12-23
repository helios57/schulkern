import type { CoachListChild, ListCoach } from '../../../gen/schulkern/core/v1/lists';
import type { PlaceChoice } from './place-filter';

/** A coach with the children the page shows; id '' are the children without one. */
export interface CoachGroup {
  readonly id: string;
  readonly heading: string;
  readonly children: readonly CoachListChild[];
}

/** What the list is narrowed to; coachId '' is every coach. */
export interface CoachFilter extends PlaceChoice {
  readonly coachId: string;
}

/**
 * The children under their coach (REQ-CUST-GOV-065; UJ-17.S128): the coaches and the children in the order of the server, whoever has nobody here is left
 * out, and the children without a coach come last. One coach alone leaves them out.
 */
export function coachGroups(
  children: readonly CoachListChild[],
  coaches: readonly ListCoach[],
  filter: CoachFilter,
): CoachGroup[] {
  const of = new Map<string, CoachListChild[]>();
  for (const c of children) {
    if (filter.siteId && c.siteId !== filter.siteId) continue;
    if (filter.levelId && c.levelId !== filter.levelId) continue;
    if (filter.coachId && c.coachUserId !== filter.coachId) continue;
    const list = of.get(c.coachUserId);
    if (list) list.push(c);
    else of.set(c.coachUserId, [c]);
  }
  const groups = coaches.map((c) => ({ id: c.userId, heading: c.heading, children: of.get(c.userId) ?? [] }));
  return [...groups, { id: '', heading: '', children: of.get('') ?? [] }].filter((g) => g.children.length > 0);
}

/** Who can be chosen for a child: the coaches of her site and those of no known site, and always the one she has. */
export function coachChoice(child: CoachListChild, coaches: readonly ListCoach[]): readonly ListCoach[] {
  return coaches.filter(
    (c) =>
      c.userId === child.coachUserId ||
      (c.mayCoach && (c.siteIds.length === 0 || !child.siteId || c.siteIds.includes(child.siteId))),
  );
}
