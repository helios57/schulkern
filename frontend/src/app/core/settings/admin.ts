import { inject } from '@angular/core';
import { CanMatchFn } from '@angular/router';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { SessionStore } from '../rpc/session.store';

/**
 * A match guard for the settings (slice 1B.1): the chosen view is the school admin's. Everyone else's
 * address matches nothing and ends on the start page (UJ-17.E6, E7). On a deep link it asks WhoAmI.
 */
export const adminOnly: CanMatchFn = async () => {
  const session = inject(SessionStore);
  if (session.me() === null) await session.start();
  return session.view() === Role.ROLE_SCHOOL_ADMIN;
};
