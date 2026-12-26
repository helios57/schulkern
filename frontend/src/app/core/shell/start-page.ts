import { Role } from '../../../gen/schulkern/core/v1/session';
import type { Start, StartFiles, StartPart } from '../start-files';

/** Who has the red bar of an alarm or a missing child besides the office (feature safety). */
const ALARMED: readonly Role[] = [Role.ROLE_TEACHER, Role.ROLE_CARE_STAFF, Role.ROLE_GUARDIAN];

/**
 * The start page of a view with what the enabled features add to it, whose files are loaded with it; what is off is not. The device knows this from its
 * visit before: after a feature was switched off or a role has changed it loads the old files ahead once more (public code, no data) and then
 * remembers the new ones.
 */
export function startFiles(view: Role, features: readonly string[]): StartFiles {
  const on = (feature: string) => features.includes(feature);
  const page = startPage(view, features);
  const admin = view === Role.ROLE_SCHOOL_ADMIN;
  const parts: readonly (readonly [StartPart, boolean])[] = [
    ['yearTodo', admin],
    ['halfDays', admin && on('schedules')],
    ['safetyFlags', admin && on('health')],
    ['emergencyTasks', page === 'overview' && on('health')],
    ['openFields', (admin || view === Role.ROLE_TEACHER || view === Role.ROLE_CARE_STAFF) && on('learning')],
    ['phoneHint', view === Role.ROLE_GUARDIAN && on('comm')],
    ['alarmBar', (page === 'overview' || ALARMED.includes(view)) && on('safety')],
  ];
  return [page, ...parts.filter(([, wanted]) => wanted).map(([part]) => part)].join(' ') as StartFiles;
}

/**
 * Which start page a view has, in the order of the routes (shell.routes.ts, features.ts): its files are loaded side by side while the routes
 * are still being matched. Which page opens is decided by the routes alone.
 */
function startPage(view: Role, features: readonly string[]): Start {
  const epochs = features.includes('epochs');
  if (view === Role.ROLE_SECRETARY || view === Role.ROLE_SCHOOL_ADMIN) return 'overview';
  if (epochs && view === Role.ROLE_TEACHER) return 'teacher';
  if (epochs && (view === Role.ROLE_STUDENT_OS || view === Role.ROLE_GUARDIAN)) return 'week';
  if (features.includes('meals') && view === Role.ROLE_KITCHEN_STAFF) return 'kitchen';
  return view === Role.ROLE_CARE_STAFF ? 'pickup' : 'home';
}
