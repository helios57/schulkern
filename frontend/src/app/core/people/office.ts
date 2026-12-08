import { inject } from '@angular/core';
import { CanMatchFn } from '@angular/router';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { SessionStore } from '../rpc/session.store';

/** The view of the office: the secretary's or the school admin's (the people area, slice 1A.1). */
export function officeView(role: Role): boolean {
  return role === Role.ROLE_SECRETARY || role === Role.ROLE_SCHOOL_ADMIN;
}

/**
 * A match guard for the people area: the chosen view is the office's. Everyone else's address
 * matches nothing and ends on the start page (UJ-17.E7). On a deep link it asks WhoAmI itself.
 */
export const officeOnly: CanMatchFn = async () => {
  const session = inject(SessionStore);
  if (session.me() === null) await session.start();
  return officeView(session.view());
};
