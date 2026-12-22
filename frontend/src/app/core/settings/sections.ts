import type { SaveSchoolSettingsRequest, SchoolSettings } from '../../../gen/schulkern/core/v1/settings';

/**
 * What one save of the settings replaces (issue 359). All cards share the one version of the settings, so a save of
 * another card (one's own, or another admin's) makes an open form stale, although nobody touched what it edits.
 * SettingsApi compares this part and saves again instead of dropping what was typed.
 */
export type SavedPart = NonNullable<SaveSchoolSettingsRequest['section']>['$case'] | { windowsOf: string };

function part(s: SchoolSettings, what: SavedPart): unknown {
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
    case 'levels':
      return [s.levels, s.gradeLabels];
    case 'rooms':
      return s.rooms.map((r) => [r.id, r.name]);
    case 'subjects':
      return s.subjects.map((x) => [x.id, x.name, x.prefix]);
    case 'sites':
      return [
        s.sites.map((x) => [x.id, x.name]),
        s.rooms.map((r) => [r.id, r.siteId]),
        s.siteTravel.map((t) => [t.siteA, t.siteB, t.minutes]),
      ];
    default:
      // A part this list does not know counts as changed.
      return undefined;
  }
}

/** Whether nobody changed the part since the form opened. */
export function untouched(opened: SchoolSettings, now: SchoolSettings, what: SavedPart): boolean {
  const before = part(opened, what);
  return before !== undefined && JSON.stringify(before) === JSON.stringify(part(now, what));
}
