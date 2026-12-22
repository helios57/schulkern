import { inject } from '@angular/core';
import { CanMatchFn } from '@angular/router';
import { Role } from '../../../gen/schulkern/core/v1/session';
import type { I18nKey } from '../../core/i18n/i18n';
import { SessionStore } from '../../core/rpc/session.store';

/** A page of *Post* as its tab. */
export interface PostTab {
  path: string;
  key: I18nKey;
}

const STAFF: readonly Role[] = [Role.ROLE_TEACHER, Role.ROLE_SECRETARY, Role.ROLE_SCHOOL_ADMIN];

/** Whether the view writes: a teacher's or the office's. */
export const staffView = (role: Role) => STAFF.includes(role);

/** The pages of *Post* a view has (PROFILES §3); empty for a view without *Post*. */
export function tabsOf(role: Role): PostTab[] {
  const announcements: PostTab = { path: 'announcements', key: 'comm.title.short' };
  const conferences: PostTab = { path: 'conferences', key: 'comm.conferences.short' };
  if (role === Role.ROLE_GUARDIAN) return [announcements, conferences, { path: 'phones', key: 'comm.phones' }];
  if (staffView(role)) return [announcements, conferences];
  return role === Role.ROLE_STUDENT_OS ? [announcements] : [];
}

/** A match guard for the views that pass; on a deep link it asks WhoAmI itself. */
export const viewIs =
  (passes: (role: Role) => boolean): CanMatchFn =>
  async () => {
    const session = inject(SessionStore);
    if (session.me() === null) await session.start();
    return passes(session.view());
  };
