import { inject } from '@angular/core';
import { CanActivateFn, CanMatchFn, Router } from '@angular/router';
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

/**
 * A match guard for what the office and every teacher read, the teacher without actions (slice 2D.12; ADR-27, *Every
 * teacher reads every student's school data*): the chosen view is the office's or a teacher's.
 */
export const officeOrTeacher: CanMatchFn = async () => {
  const session = inject(SessionStore);
  if (session.me() === null) await session.start();
  return officeView(session.view()) || session.view() === Role.ROLE_TEACHER;
};

/**
 * A match guard for what a teacher and the school admin use, the secretary not (slice 2F.5: the sheet of an offering): the chosen view
 * is the school admin's or a teacher's.
 */
export const teacherOrAdmin: CanMatchFn = async () => {
  const session = inject(SessionStore);
  if (session.me() === null) await session.start();
  return session.view() === Role.ROLE_SCHOOL_ADMIN || session.view() === Role.ROLE_TEACHER;
};

/** The view that reads the audit trail (slice 1B.3): the school admin's or the DPO's (PROFILES §3). */
export function auditView(role: Role): boolean {
  return role === Role.ROLE_SCHOOL_ADMIN || role === Role.ROLE_DPO_AUDITOR;
}

/**
 * A match guard for the audit trail (/audit): the chosen view reads it. Everyone else's address
 * matches nothing and ends on the start page (UJ-17.E6, E7).
 */
export const auditOnly: CanMatchFn = async () => {
  const session = inject(SessionStore);
  if (session.me() === null) await session.start();
  return auditView(session.view());
};

/**
 * A match guard for the teacher's pages (/coachees, slice 2C.1): the chosen view is the teacher's.
 * Everyone else's address matches nothing and ends on the start page. On a deep link it asks WhoAmI itself.
 */
export const teacherOnly: CanMatchFn = async () => {
  const session = inject(SessionStore);
  if (session.me() === null) await session.start();
  return session.view() === Role.ROLE_TEACHER;
};

/** A match guard for one's own children (the lunch, slice 3A.1): the chosen view is a guardian's. */
export const guardianOnly: CanMatchFn = async () => {
  const session = inject(SessionStore);
  if (session.me() === null) await session.start();
  return session.view() === Role.ROLE_GUARDIAN;
};

/** The view that signs its person up for a staff meal (slice 3A.4): every staff role but the DPO. */
export function staffMealView(role: Role): boolean {
  return (
    role !== Role.ROLE_GUARDIAN &&
    role !== Role.ROLE_STUDENT_OS &&
    role !== Role.ROLE_DPO_AUDITOR &&
    role !== Role.ROLE_UNSPECIFIED &&
    role !== Role.UNRECOGNIZED
  );
}

/** A match guard for the own staff meal (/meals, slice 3A.4): the chosen view is a staff role's but not the DPO's. */
export const staffMealOnly: CanMatchFn = async () => {
  const session = inject(SessionStore);
  if (session.me() === null) await session.start();
  return staffMealView(session.view());
};

/** The view that keeps the lunch of every child (slice 3A.1): finance's or the office's. */
export function mealStaffView(role: Role): boolean {
  return officeView(role) || role === Role.ROLE_FINANCE_ADMIN;
}

/** A match guard for the lunch of every child (/meals, slice 3A.1): the chosen view is finance's or the office's. */
export const mealStaffOnly: CanMatchFn = async () => {
  const session = inject(SessionStore);
  if (session.me() === null) await session.start();
  return mealStaffView(session.view());
};

/** A match guard for the kitchen's pages (/kitchen, slice 3A.1): the chosen view is the kitchen's. */
export const kitchenOnly: CanMatchFn = async () => {
  const session = inject(SessionStore);
  if (session.me() === null) await session.start();
  return session.view() === Role.ROLE_KITCHEN_STAFF;
};

/**
 * A match guard for the family's start page (slice 2C.4): the chosen view is a student's or a guardian's.
 * On a deep link it asks WhoAmI itself.
 */
export const familyOnly: CanMatchFn = async () => {
  const session = inject(SessionStore);
  if (session.me() === null) await session.start();
  return session.view() === Role.ROLE_STUDENT_OS || session.view() === Role.ROLE_GUARDIAN;
};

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
