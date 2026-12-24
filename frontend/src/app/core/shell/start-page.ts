import { Role } from '../../../gen/schulkern/core/v1/session';
import type { Start } from '../start-files';

/**
 * Which start page a view has, in the order of the routes (shell.routes.ts, features.ts): its files are loaded side by side while the routes
 * are still being matched. Which page opens is decided by the routes alone.
 */
export function startPage(view: Role, features: readonly string[]): Start {
  const epochs = features.includes('epochs');
  if (view === Role.ROLE_SECRETARY || view === Role.ROLE_SCHOOL_ADMIN) return 'overview';
  if (epochs && view === Role.ROLE_TEACHER) return 'teacher';
  if (epochs && (view === Role.ROLE_STUDENT_OS || view === Role.ROLE_GUARDIAN)) return 'week';
  if (features.includes('meals') && view === Role.ROLE_KITCHEN_STAFF) return 'kitchen';
  return view === Role.ROLE_CARE_STAFF ? 'pickup' : 'home';
}
