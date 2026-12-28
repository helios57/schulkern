import { Injector, inject, runInInjectionContext } from '@angular/core';
import { CanActivateFn, CanMatchFn, RedirectCommand, Router } from '@angular/router';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { SessionStore } from '../rpc/session.store';

/** The view of the office: the secretary's or the school admin's (the people area, slice 1A.1). */
export function officeView(role: Role): boolean {
  return role === Role.ROLE_SECRETARY || role === Role.ROLE_SCHOOL_ADMIN;
}

/** The view that reads the audit trail (slice 1B.3): the school admin's or the DPO's (PROFILES §3). */
export function auditView(role: Role): boolean {
  return role === Role.ROLE_SCHOOL_ADMIN || role === Role.ROLE_DPO_AUDITOR;
}

const teacherView = (role: Role) => role === Role.ROLE_TEACHER;
const guardianView = (role: Role) => role === Role.ROLE_GUARDIAN;
const kitchenView = (role: Role) => role === Role.ROLE_KITCHEN_STAFF;
export const familyView = (role: Role) => role === Role.ROLE_STUDENT_OS || role === Role.ROLE_GUARDIAN;

/** A guard that says which view it is for, for whoever asks without going there (OfflineReady). */
export type ViewGuard = CanMatchFn & { readonly fits: (role: Role) => boolean };

/**
 * A match guard for an address that means another page in each view (the start page): the chosen view decides, and it never changes.
 * On a deep link it asks WhoAmI itself.
 */
export const viewIs = (fits: (role: Role) => boolean): ViewGuard => {
  const guard: CanMatchFn = async () => {
    const session = inject(SessionStore);
    if (session.me() === null) await session.start();
    return fits(session.view());
  };
  return Object.assign(guard, { fits });
};

/** The `info` of the navigation after a person chose another view in the account menu (Shell.choose): the view she was in before. */
export interface ViewChosen {
  readonly viewBefore: Role;
}

/** The view before the one she has just chosen; undefined for every other navigation. */
const viewBefore = (router: Router): Role | undefined =>
  (router.currentNavigation()?.extras.info as ViewChosen | undefined)?.viewBefore;

/**
 * A match guard for a page of one view: a link leads there whichever view is open, from an email too. A person who has the role is
 * switched to it, and the header says so (UJ-11.E50); everyone else's address matches nothing and ends on the start page
 * (UJ-17.E6, E7). Switching gives no right: the server decides by her roles. When she has just chosen her view herself, the page she
 * was on does not switch her back: it is matched for the chosen view, or the start page follows.
 */
export const viewFor = (fits: (role: Role) => boolean): ViewGuard => {
  const guard: CanMatchFn = async () => {
    const session = inject(SessionStore);
    const chosen = viewBefore(inject(Router)) !== undefined;
    if (session.me() === null) await session.start();
    if (fits(session.view())) return true;
    if (chosen) return false;
    const role = session.roles().find(fits);
    if (role === undefined) return false;
    session.choose(role);
    return true;
  };
  return Object.assign(guard, { fits });
};

/** The people area: the office's view. */
export const officeOnly = viewFor(officeView);

/** One's own children (the menus of the lunch, slice 3A.4; an absence, slice 6C.1): a guardian's view. */
export const guardianOnly = viewFor(guardianView);

/** The view of everybody who works at the school, every staff role but the DPO: signs up for a staff meal (slice 3A.4), has a week in the staff plan (slice 7B.2). */
export function staffMealView(role: Role): boolean {
  return (
    role !== Role.ROLE_GUARDIAN &&
    role !== Role.ROLE_STUDENT_OS &&
    role !== Role.ROLE_DPO_AUDITOR &&
    role !== Role.ROLE_UNSPECIFIED &&
    role !== Role.UNRECOGNIZED
  );
}

/** Who has documents of her own or of her children for the school (/papers, slices 9B.47 and 9B.48): everybody but a student. */
export const documentOwners = viewFor(
  (role) => role !== Role.ROLE_STUDENT_OS && role !== Role.ROLE_UNSPECIFIED && role !== Role.UNRECOGNIZED,
);

/** The own week in the staff plan (/my-staff-week, slice 7B.2). */
export const staffWeekOnly = viewFor(staffMealView);

/** The view that keeps the lunch of every child (slice 3A.1): finance's or the office's. */
export function mealStaffView(role: Role): boolean {
  return officeView(role) || role === Role.ROLE_FINANCE_ADMIN;
}

/** The lunch of every child (slice 3A.1): finance's or the office's view. */
export const mealStaffOnly = viewFor(mealStaffView);

/** The view that reads who may collect a child (slice 9B.2): the care staff's or the office's. */
export function pickupView(role: Role): boolean {
  return officeView(role) || role === Role.ROLE_CARE_STAFF;
}

/** Who may collect which child (/pickup). */
export const pickupOnly = viewFor(pickupView);

/** The care staff's start page is that list. */
export const careStart = viewIs((role) => role === Role.ROLE_CARE_STAFF);

/** The changes in the families that finance looks at (slice 9B.2): finance's or the school admin's view. */
export const familyChangesOnly = viewFor((role) => role === Role.ROLE_FINANCE_ADMIN || role === Role.ROLE_SCHOOL_ADMIN);

/** The kitchen's pages (/kitchen, slice 3A.1). */
export const kitchenOnly = viewFor(kitchenView);

/**
 * What the office and every teacher read, the teacher without actions (slice 2D.12; ADR-27, *Every teacher reads every student's school
 * data*).
 */
export const officeOrTeacher = viewFor((role) => officeView(role) || teacherView(role));

/** The lists of the children (/lists): every teacher's and the office's, the coach list also the care staff's (slice 9B.7). */
export const listReaders = viewFor((role) => officeView(role) || teacherView(role) || role === Role.ROLE_CARE_STAFF);

/** What a teacher and the school admin use, the secretary not (slice 2F.5: the sheet of an offering). */
export const teacherOrAdmin = viewFor((role) => role === Role.ROLE_SCHOOL_ADMIN || teacherView(role));

/** The audit trail (/audit). */
export const auditOnly = viewFor(auditView);

/** The teacher's pages (/coachees, slice 2C.1). */
export const teacherOnly = viewFor(teacherView);

/**
 * The family's pages (/plan). Staff open the plan of a student they act for with ?student= (slice 2C.3) in their own view. This guard
 * alone keeps the student while they move about in the area: no link, filter or search of its pages has to name her. The student in the
 * address of a family's view is the own child, whom nobody takes along into a view as staff.
 */
const familyBehalf: CanMatchFn = async (route, segments, ...rest) => {
  const session = inject(SessionStore);
  const injector = inject(Injector);
  const router = inject(Router);
  const navigation = router.currentNavigation();
  const before = viewBefore(router);
  if (session.me() === null) await session.start();
  if (navigation && !familyView(session.view())) {
    const target = navigation.initialUrl;
    if (target.queryParamMap.has('student')) return true;
    const here = router.parseUrl(router.url);
    const student = here.queryParamMap.get('student');
    const behalf = before === undefined || !familyView(before);
    if (behalf && student && here.root.children['primary']?.segments[0]?.path === 'plan') {
      const kept = router.parseUrl(router.serializeUrl(target));
      kept.queryParams = { ...kept.queryParams, student };
      const { state, replaceUrl, info } = navigation.extras;
      return new RedirectCommand(kept, { state, replaceUrl, info });
    }
  }
  return runInInjectionContext(injector, () => viewFor(familyView)(route, segments, ...rest)) as Promise<boolean>;
};
export const familyOrBehalf: ViewGuard = Object.assign(familyBehalf, { fits: familyView });

/**
 * The address of a notice about one's own child: it opens the page as a guardian, also for a teacher who is in her view as a teacher, whose
 * page at the same address is another one. Its route names that page, which it never draws itself: a route without one ends at the start
 * page (withEnd).
 */
export const asGuardian =
  (address: string): CanActivateFn =>
  async () => {
    const [session, router] = [inject(SessionStore), inject(Router)];
    if (session.me() === null) await session.start();
    session.choose(Role.ROLE_GUARDIAN);
    return router.parseUrl(address);
  };

/** A family's pages: a guardian's or a student's view (/half-days, the form of a survey). */
export const familyOnly = viewFor(familyView);

/** An address that is another page in each view: the start page, /surveys, /meals, /exports. */
export const officeStart = viewIs(officeView);
export const adminStart = viewIs((role) => role === Role.ROLE_SCHOOL_ADMIN);
export const teacherStart = viewIs(teacherView);
export const familyStart = viewIs(familyView);
export const guardianStart = viewIs(guardianView);
export const mealStaffStart = viewIs(mealStaffView);
export const staffMealStart = viewIs(staffMealView);
export const kitchenStart = viewIs(kitchenView);
