import { Role } from '../../../gen/schulkern/core/v1/session';
import { dailyEntry, dailyTabs } from './daily';

const ids = (view: Role, ...features: string[]) => dailyTabs(view, features).map((t) => t.id);

describe('the daily area of the menu', () => {
  it('shows each view the pages of the enabled features only', () => {
    const all = ['epochs', 'bus', 'absences', 'care'];
    expect(ids(Role.ROLE_SECRETARY, ...all)).toEqual(['absences', 'daysheet', 'bus', 'visits', 'chores']);
    expect(ids(Role.ROLE_TEACHER, ...all)).toEqual(['absences', 'daysheet', 'visits', 'chores']);
    expect(ids(Role.ROLE_GUARDIAN, ...all)).toEqual(['absences']);
    expect(ids(Role.ROLE_KITCHEN_STAFF, ...all)).toEqual([]);
    // The lunch is a page of the daily area for a family; the team has the lunch list there (slice 7B.7), the kitchen its own entry.
    expect(ids(Role.ROLE_GUARDIAN, ...all, 'meals')).toEqual(['absences', 'meals']);
    expect(ids(Role.ROLE_TEACHER, 'meals')).toEqual(['visits', 'chores', 'lunch']);
    expect(ids(Role.ROLE_CARE_STAFF, 'meals')).toEqual(['visits', 'chores', 'lunch']);
    expect(ids(Role.ROLE_KITCHEN_STAFF, 'meals')).toEqual([]);
    expect(ids(Role.ROLE_SECRETARY, 'meals')).toEqual(['visits', 'chores', 'lunch']);
    expect(ids(Role.ROLE_SCHOOL_ADMIN)).toEqual(['visits', 'chores']);
    // Who is there comes first (slice 7B.3); the care staff has it too, a family never.
    expect(ids(Role.ROLE_TEACHER, ...all, 'safety')).toEqual([
      'attendance',
      'absences',
      'daysheet',
      'visits',
      'chores',
    ]);
    expect(ids(Role.ROLE_CARE_STAFF, ...all, 'safety')).toEqual(['attendance', 'visits', 'chores']);
    expect(ids(Role.ROLE_GUARDIAN, ...all, 'safety')).toEqual(['absences']);
    expect(ids(Role.ROLE_KITCHEN_STAFF, ...all, 'safety')).toEqual([]);
  });

  it('has one entry, and the day sheet or the lunch alone keeps its own', () => {
    expect(dailyEntry(Role.ROLE_SECRETARY, ['epochs'])).toBeUndefined();
    expect(dailyEntry(Role.ROLE_SECRETARY, ['epochs', 'bus'])).toEqual({
      path: '/modules/daysheet',
      label: 'shell.nav.daily',
    });
    expect(dailyEntry(Role.ROLE_SCHOOL_ADMIN, ['bus'])?.label).toBe('shell.nav.daily');
    // The visits and the chores are there without any feature.
    for (const role of [Role.ROLE_SCHOOL_ADMIN, Role.ROLE_TEACHER, Role.ROLE_CARE_STAFF])
      expect(dailyEntry(role, [])).toEqual({ path: '/visits', label: 'shell.nav.daily' });
    expect(dailyEntry(Role.ROLE_TEACHER, ['absences'])?.label).toBe('shell.nav.presence');
    expect(dailyEntry(Role.ROLE_GUARDIAN, ['absences', 'epochs'])?.label).toBe('shell.daily.absences');
    expect(dailyEntry(Role.ROLE_GUARDIAN, ['bus'])).toBeUndefined();
    // A family has the chores only while it has some to see; the lunch keeps its own entry beside them.
    for (const role of [Role.ROLE_GUARDIAN, Role.ROLE_STUDENT_OS])
      expect(dailyEntry(role, [], true)).toEqual({ path: '/chores/mine', label: 'shell.daily.chores' });
    expect(dailyEntry(Role.ROLE_GUARDIAN, ['meals'], true)).toBeUndefined();
    expect(dailyTabs(Role.ROLE_KITCHEN_STAFF, [], true)).toEqual([]);
    expect(dailyEntry(Role.ROLE_GUARDIAN, ['meals'])).toBeUndefined();
    expect(dailyEntry(Role.ROLE_GUARDIAN, ['meals', 'absences'])).toEqual({
      path: '/absences',
      label: 'shell.nav.daily',
    });
  });
});
