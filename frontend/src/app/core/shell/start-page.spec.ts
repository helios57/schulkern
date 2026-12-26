import { Role } from '../../../gen/schulkern/core/v1/session';
import { startFiles } from './start-page';

describe('startFiles', () => {
  it('follows the routes of the start page', () => {
    const all = ['epochs', 'meals'];
    expect(startFiles(Role.ROLE_SECRETARY, all)).toBe('overview');
    expect(startFiles(Role.ROLE_SCHOOL_ADMIN, [])).toBe('overview yearTodo');
    expect(startFiles(Role.ROLE_TEACHER, all)).toBe('teacher');
    expect(startFiles(Role.ROLE_GUARDIAN, all)).toBe('week');
    expect(startFiles(Role.ROLE_STUDENT_OS, all)).toBe('week');
    expect(startFiles(Role.ROLE_KITCHEN_STAFF, all)).toBe('kitchen');
    expect(startFiles(Role.ROLE_CARE_STAFF, all)).toBe('pickup');
    expect(startFiles(Role.ROLE_FINANCE_ADMIN, all)).toBe('home');
    // Without the feature everyone keeps the plain start page.
    for (const role of [Role.ROLE_TEACHER, Role.ROLE_GUARDIAN, Role.ROLE_KITCHEN_STAFF])
      expect(startFiles(role, [])).toBe('home');
  });

  it('adds what the enabled features show there, and nothing that is off', () => {
    const all = ['epochs', 'meals', 'schedules', 'health', 'learning', 'comm'];
    expect(startFiles(Role.ROLE_SCHOOL_ADMIN, all)).toBe(
      'overview yearTodo halfDays safetyFlags emergencyTasks openFields',
    );
    expect(startFiles(Role.ROLE_SCHOOL_ADMIN, ['schedules'])).toBe('overview yearTodo halfDays');
    expect(startFiles(Role.ROLE_SECRETARY, all)).toBe('overview emergencyTasks');
    expect(startFiles(Role.ROLE_TEACHER, all)).toBe('teacher openFields');
    expect(startFiles(Role.ROLE_CARE_STAFF, all)).toBe('pickup openFields');
    expect(startFiles(Role.ROLE_GUARDIAN, all)).toBe('week phoneHint');
    expect(startFiles(Role.ROLE_GUARDIAN, ['comm'])).toBe('home phoneHint');
    expect(startFiles(Role.ROLE_STUDENT_OS, all)).toBe('week');
    expect(startFiles(Role.ROLE_KITCHEN_STAFF, all)).toBe('kitchen');
    for (const role of [Role.ROLE_SECRETARY, Role.ROLE_TEACHER, Role.ROLE_CARE_STAFF])
      expect(startFiles(role, ['safety'])).toMatch(/ alarmBar$/);
    expect(startFiles(Role.ROLE_GUARDIAN, ['safety'])).toBe('home alarmBar');
    expect(startFiles(Role.ROLE_STUDENT_OS, ['safety'])).toBe('home');
  });
});
