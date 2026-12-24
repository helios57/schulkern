import { Role } from '../../../gen/schulkern/core/v1/session';
import { startPage } from './start-page';

describe('startPage', () => {
  it('follows the routes of the start page', () => {
    const all = ['epochs', 'meals'];
    expect(startPage(Role.ROLE_SECRETARY, all)).toBe('overview');
    expect(startPage(Role.ROLE_SCHOOL_ADMIN, [])).toBe('overview');
    expect(startPage(Role.ROLE_TEACHER, all)).toBe('teacher');
    expect(startPage(Role.ROLE_GUARDIAN, all)).toBe('week');
    expect(startPage(Role.ROLE_STUDENT_OS, all)).toBe('week');
    expect(startPage(Role.ROLE_KITCHEN_STAFF, all)).toBe('kitchen');
    expect(startPage(Role.ROLE_CARE_STAFF, all)).toBe('pickup');
    expect(startPage(Role.ROLE_FINANCE_ADMIN, all)).toBe('home');
    // Without the feature everyone keeps the plain start page.
    for (const role of [Role.ROLE_TEACHER, Role.ROLE_GUARDIAN, Role.ROLE_KITCHEN_STAFF])
      expect(startPage(role, [])).toBe('home');
  });
});
