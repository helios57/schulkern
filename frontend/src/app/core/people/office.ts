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

/**
 * A match guard for the family's start page (slice 2C.4): the chosen view is a student's or a guardian's.
 * On a deep link it asks WhoAmI itself.
 */
export const familyOnly: CanMatchFn = async () => {
  const session = inject(SessionStore);
  if (session.me() === null) await session.start();
  return session.view() === Role.ROLE_STUDENT_OS || session.view() === Role.ROLE_GUARDIAN;
};
