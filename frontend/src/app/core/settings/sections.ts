import type { SaveSchoolSettingsRequest, SchoolSettings } from '../../../gen/schulkern/core/v1/settings';

/**
 * What one save of the settings replaces (issue 359). All cards share the one version of the settings, so a save of
 * another card (one's own, or another admin's) makes an open form stale, although nobody touched what it edits.
 * SettingsApi compares this part and saves again instead of dropping what was typed.
 */
export type SavedPart =
  | NonNullable<SaveSchoolSettingsRequest['section']>['$case']
  | { windowsOf: string }
  | { sitesWithRooms: readonly string[] }
  | 'newGrid';

function part(s: SchoolSettings, what: SavedPart): unknown {
  if (typeof what === 'object' && 'sitesWithRooms' in what) {
    return [
      s.sites.map((x) => [x.id, x.name]),
      s.rooms.filter((r) => what.sitesWithRooms.includes(r.id)).map((r) => [r.id, r.siteId]),
      s.siteTravel.map((t) => [t.siteA, t.siteB, t.minutes]),
    ];
  }
  if (typeof what === 'object') {
    return [
      s.timeGrids.some((g) => g.id === what.windowsOf),
      s.timeWindows
        .filter((w) => w.gridId === what.windowsOf)
        .map((w) => [w.id, w.weekday, w.startsAt, w.endsAt, w.kind, w.label]),
    ];
  }
  switch (what) {
    case 'school':
      return [s.school];
    case 'calendar':
      return [s.calendar, s.nextCalendar];
    case 'signIn':
      return [s.signIn];
    case 'apiAccess':
      return [s.apiAccess];
    case 'languages':
      return [s.languages];
    case 'coDecideGrade':
      return [s.coDecideGrade];
    case 'schoolStart':
      return [s.schoolStart];
    case 'roleNames':
      return s.roleNames.map((n) => [n.role, n.name]);
    case 'noon':
    case 'dayParts':
      return [s.noon, s.dayParts];
    case 'levels':
      return [s.levels, s.gradeLabels];
    case 'rooms':
      return s.rooms.map((r) => [r.id, r.name]);
    case 'subjects':
      return s.subjects.map((x) => [x.id, x.name, x.prefix]);
    case 'newGrid':
      return ['added']; // adds a row; the server itself checks name, site and level
    default:
      // A part this list does not know counts as changed.
      return undefined;
  }
}

/**
 * The part a save of a card replaces. The card *Standorte* replaces the sites, the travel times and the place of the rooms
 * this admin moves; a room that is gone meanwhile is no reason to refuse the rest.
 */
export function partOf(section: NonNullable<SaveSchoolSettingsRequest['section']>, now: SchoolSettings): SavedPart {
  if (section.$case !== 'sites') return section.$case;
  const there = new Set(now.rooms.map((r) => r.id));
  return { sitesWithRooms: section.sites.rooms.map((r) => r.id).filter((id) => there.has(id)) };
}

/** The section without the moves of rooms that are gone. */
export function forNow<T extends NonNullable<SaveSchoolSettingsRequest['section']>>(
  section: T,
  now: SchoolSettings,
): T {
  if (section.$case !== 'sites') return section;
  const there = new Set(now.rooms.map((r) => r.id));
  return { ...section, sites: { ...section.sites, rooms: section.sites.rooms.filter((r) => there.has(r.id)) } };
}

/** Whether nobody changed the part since the form opened. */
export function untouched(opened: SchoolSettings, now: SchoolSettings, what: SavedPart): boolean {
  const before = part(opened, what);
  return before !== undefined && JSON.stringify(before) === JSON.stringify(part(now, what));
}
