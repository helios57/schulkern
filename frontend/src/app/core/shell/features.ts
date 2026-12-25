import { inject } from '@angular/core';
import { CanMatchFn, Routes } from '@angular/router';
import { familyOrBehalf, familyStart, kitchenStart, listReaders, officeStart, teacherStart } from '../people/office';
import { SessionStore } from '../rpc/session.store';
import { OFFLINE_READY } from './offline-ready';

/** A feature's lazy route tree under a path of the signed-in shell. */
export interface FeatureEntry {
  /** The feature's name as WhoAmI lists it (SCHULKERN_FEATURES). */
  feature: string;
  loadChildren: () => Promise<Routes>;
  /** Its path where another entry of the catalog has the same one; the first that matches the view wins. */
  path?: string;
  /** The view its pages belong to, when it is one alone, or where another entry with the same path serves another view. */
  view?: CanMatchFn;
  /** One of its pages opens without a network: its route carries the mark too (OFFLINE_READY). */
  offlineReady?: boolean;
}

/** The lunch lines leave as a CSV (slice 3A.6): the lunch is on, and no feature turns the lines into invoices. */
export function mealExportOn(features: readonly string[]): boolean {
  return features.includes('meals') && !features.includes('finance');
}

/**
 * The features the frontend knows (ADR-24), each with its lazy route tree, by path. A feature is
 * reachable only when WhoAmI lists it (SCHULKERN_FEATURES on the server): otherwise its routes do not
 * match and its code is never downloaded. The epochs feature lives under /modules (*Module*) for the staff and under /plan for students and guardians.
 */
export const featureCatalog: Readonly<Record<string, FeatureEntry>> = {
  modules: {
    feature: 'epochs',
    loadChildren: () => import('../../features/epochs/epochs.routes').then((m) => m.epochsRoutes),
  },
  // The student's plan of the epochs feature (slice 2B.1): the week planner.
  plan: {
    feature: 'epochs',
    loadChildren: () => import('../../features/epochs/plan/plan.routes').then((m) => m.planRoutes),
    view: familyOrBehalf,
  },
  // The coach's plans of the epochs feature (slice 2C.1): a teacher's view.
  coachees: {
    feature: 'epochs',
    loadChildren: () => import('../../features/epochs/coach/coach.routes').then((m) => m.coachRoutes),
  },
  // The half-days of the feature schedules (milestone 5B): a guardian's *Stundenplan* and the school admin's requests.
  'half-days': {
    feature: 'schedules',
    loadChildren: () => import('../../features/schedules/schedules.routes').then((m) => m.schedulesRoutes),
  },
  // The year reports of the feature learning (milestone 6B): the team's, the office's and the templates of the school.
  'year-reports': {
    feature: 'learning',
    loadChildren: () => import('../../features/learning/learning.routes').then((m) => m.learningRoutes),
  },
  // The report of a student as the staff reads it (slice 2G.2).
  reports: {
    feature: 'epochs',
    loadChildren: () => import('../../features/epochs/reports/reports.routes').then((m) => m.reportsRoutes),
  },
  // The anonymous surveys of an epoch (slice 2H.1): the school admin's page, a family's forms, the results of teachers.
  surveys: {
    feature: 'epochs',
    loadChildren: () => import('../../features/epochs/surveys/surveys.routes').then((m) => m.surveysRoutes),
  },
  // The health data, the emergency cards and the access log of the feature health (milestone 6A).
  health: {
    feature: 'health',
    offlineReady: true, // *Notfall*
    loadChildren: () => import('../../features/health/health.routes').then((m) => m.healthRoutes),
  },
  // The children's logins for external services (issue 398): the school's overview, a family's own.
  logins: {
    feature: 'logins',
    loadChildren: () => import('../../features/logins/logins.routes').then((m) => m.loginsRoutes),
  },
  // The week plans of the children (issue 518): the team's overview, a family's own.
  'week-plans': {
    feature: 'weekplans',
    loadChildren: () => import('../../features/weekplans/weekplans.routes').then((m) => m.weekplansRoutes),
  },
  // The office's exports of the epochs feature (slice 2E.1): the enrolments CSV, the participant lists and the history.
  exports: {
    feature: 'epochs',
    view: officeStart,
    loadChildren: () => import('../../features/epochs/exports/exports.routes').then((m) => m.exportsRoutes),
  },
  // *Post* of the comm feature (slice 8A.1): the announcements of the school.
  post: {
    feature: 'comm',
    loadChildren: () => import('../../features/comm/comm.routes').then((m) => m.commRoutes),
  },
  // *Dokumente* of a family (slice 6B.3): the finished year reports. Its notices open it in the view as a guardian.
  documents: {
    feature: 'learning',
    loadChildren: () => import('../../features/learning/family.routes').then((m) => m.documentsRoutes),
  },
  // The lunch of the meals feature (slice 3A.1): a guardian's children, or every child for finance and the office.
  meals: {
    feature: 'meals',
    loadChildren: () => import('../../features/meals/meals.routes').then((m) => m.mealsRoutes),
  },
  // The lunch lines for the accounting (slice 3A.6), for a view that does not match the exports of the epochs feature.
  mealExports: {
    path: 'exports',
    feature: 'meals',
    loadChildren: () => import('../../features/meals/meals.routes').then((m) => m.mealExportRoutes),
  },
  // The kitchen list of the meals feature (slice 3A.1): the kitchen's view.
  kitchen: {
    feature: 'meals',
    offlineReady: true,
    loadChildren: () => import('../../features/meals/meals.routes').then((m) => m.kitchenRoutes),
  },
  // The lunch list (slice 7B.7): the office, the teachers, the care staff and the kitchen.
  lunch: {
    feature: 'meals',
    loadChildren: () => import('../../features/meals/meals.routes').then((m) => m.lunchRoutes),
  },
  // The absences of the children (slices 6C.1, 6C.2): a guardian reports, the teachers and the office read the day.
  absences: {
    feature: 'absences',
    loadChildren: () => import('../../features/absences/absences.routes').then((m) => m.absencesRoutes),
  },
  // Who is there (slice 7B.3): every teacher's, the care staff's and the office's view.
  attendance: {
    feature: 'safety',
    view: listReaders,
    loadChildren: () => import('../../features/safety/safety.routes').then((m) => m.attendanceRoutes),
    offlineReady: true,
  },
  // A child who is missing after an alarm (slice 7B.5): the staff who know of her, and her parents once they were told.
  missing: {
    feature: 'safety',
    loadChildren: () => import('../../features/safety/safety.routes').then((m) => m.missingRoutes),
  },
  // Who rides the school bus when (slice 6C.0): the office's view.
  bus: {
    feature: 'bus',
    loadChildren: () => import('../../features/bus/bus.routes').then((m) => m.busRoutes),
  },
};

/**
 * A match guard for one feature: WhoAmI lists it. On a deep link the guard runs before the shell's
 * resolver has asked WhoAmI, so it asks itself.
 */
export const featureOn =
  (name: string): CanMatchFn =>
  async () => {
    const session = inject(SessionStore);
    if (session.me() === null) await session.start();
    return session.features().includes(name);
  };

/**
 * Ends every level of an area's routes with the way to the start page, for an address that is no page of the view. Without it the bare
 * address of an area (/surveys, /half-days) would be an empty page for whoever has none there: the router takes a route as matched when
 * nothing of the address is left, although none of its children matched. A route without a path takes what follows it too, so it is the
 * last one of its level.
 */
export function withEnd(routes: Routes): Routes {
  return [
    ...routes.map((r) => (r.children ? { ...r, children: withEnd(r.children) } : r)),
    { path: '**', redirectTo: '/' },
  ];
}

/** The routes of the catalog's features, for the signed-in shell's children. */
export function featureRoutes(catalog: Readonly<Record<string, FeatureEntry>> = featureCatalog): Routes {
  return Object.entries(catalog).map(([key, entry]) => ({
    path: entry.path ?? key,
    canMatch: [featureOn(entry.feature), ...(entry.view ? [entry.view] : [])],
    loadChildren: async () => withEnd(await entry.loadChildren()),
    ...(entry.offlineReady ? { data: OFFLINE_READY } : {}),
  }));
}

/**
 * The start page of a feature for a view: a teacher's and a student's or guardian's *Meine Woche* of the epochs feature (slices 2C.2, 2C.4). It
 * comes before the core start page, which everyone else (and a teacher without the feature) keeps.
 */
export function startRoutes(): Routes {
  return [
    {
      path: '',
      pathMatch: 'full',
      canMatch: [featureOn('epochs'), teacherStart],
      loadChildren: () => import('../../features/epochs/teacher/start.routes').then((m) => m.teacherStartRoutes),
    },
    {
      path: '',
      pathMatch: 'full',
      canMatch: [featureOn('epochs'), familyStart],
      loadChildren: () => import('../../features/epochs/plan/week.routes').then((m) => m.weekStartRoutes),
    },
    // The kitchen starts on its list (slice 3A.1). The router does not ask the guards of a route that redirects, so the redirect stands below the route
    // with the guards: anyone else would go to /kitchen and back to / until the router gives up.
    {
      path: '',
      pathMatch: 'full',
      canMatch: [featureOn('meals'), kitchenStart],
      children: [{ path: '', pathMatch: 'full', redirectTo: '/kitchen' }],
    },
  ];
}
