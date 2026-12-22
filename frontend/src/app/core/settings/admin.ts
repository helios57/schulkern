import { Role } from '../../../gen/schulkern/core/v1/session';
import { viewFor } from '../people/office';

/** A match guard for the settings (slice 1B.1): the school admin's view (viewFor). */
export const adminOnly = viewFor((role) => role === Role.ROLE_SCHOOL_ADMIN);
