import { Role } from '../../../gen/schulkern/core/v1/session';
import type { I18nKey } from '../../core/i18n/i18n';
import { officeView } from '../../core/people/office';

/** A page of *Post* as its tab. */
export interface PostTab {
  path: string;
  key: I18nKey;
}

/** Who writes messages (PROFILES §3, row "1:1 threads"); the care and the drivers get the page with their duties. */
const WRITERS: readonly Role[] = [
  Role.ROLE_GUARDIAN,
  Role.ROLE_STUDENT_OS,
  Role.ROLE_TEACHER,
  Role.ROLE_SECRETARY,
  Role.ROLE_SCHOOL_ADMIN,
  Role.ROLE_FINANCE_ADMIN,
];

const STAFF: readonly Role[] = [Role.ROLE_TEACHER, Role.ROLE_SECRETARY, Role.ROLE_SCHOOL_ADMIN];

/** Whether the view writes: a teacher's or the office's. */
export const staffView = (role: Role) => STAFF.includes(role);

/** The pages of *Post* a view has (PROFILES §3); empty for a view without *Post*. */
export function tabsOf(role: Role): PostTab[] {
  const announcements: PostTab = { path: 'announcements', key: 'comm.title.short' };
  const conferences: PostTab = { path: 'conferences', key: 'comm.conferences.short' };
  const calendar: PostTab = { path: 'calendar', key: 'comm.cal.title' };
  const messages: PostTab = { path: 'messages', key: 'comm.msg.title' };
  const phones: PostTab = { path: 'phones', key: 'comm.phones' };
  if (role === Role.ROLE_GUARDIAN) return [announcements, calendar, messages, conferences, phones];
  // Papers and photos outside Schulkern (UJ-04.S55); a guardian reaches her consents from the account.
  if (officeView(role))
    return [announcements, messages, conferences, { path: 'consents', key: 'comm.consents' }, phones];
  if (staffView(role)) return [announcements, messages, conferences, phones];
  if (role === Role.ROLE_STUDENT_OS) return [announcements, calendar, messages];
  if (role === Role.ROLE_CARE_STAFF) return [conferences];
  return WRITERS.includes(role) ? [messages] : [];
}
