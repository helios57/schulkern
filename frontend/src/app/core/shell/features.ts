import { inject } from '@angular/core';
import { CanMatchFn, Routes } from '@angular/router';
import { familyOnly, teacherOnly } from '../people/office';
import { SessionStore } from '../rpc/session.store';

/** A feature's lazy route tree under a path of the signed-in shell. */
export interface FeatureEntry {
  /** The feature's name as WhoAmI lists it (SCHULKERN_FEATURES). */
  feature: string;
  loadChildren: () => Promise<Routes>;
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
  // The office's exports of the epochs feature (slice 2E.1): the enrolments CSV, the participant lists and the history.
  exports: {
    feature: 'epochs',
    loadChildren: () => import('../../features/epochs/exports/exports.routes').then((m) => m.exportsRoutes),
  },
  // *Post* of the comm feature (slice 8A.1): the announcements of the school.
  post: {
    feature: 'comm',
    loadChildren: () => import('../../features/comm/comm.routes').then((m) => m.commRoutes),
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
  return Object.entries(catalog).map(([path, entry]) => ({
    path,
    canMatch: [featureOn(entry.feature)],
    loadChildren: async () => withEnd(await entry.loadChildren()),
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
      canMatch: [featureOn('epochs'), teacherOnly],
      loadChildren: () => import('../../features/epochs/teacher/start.routes').then((m) => m.teacherStartRoutes),
    },
    {
      path: '',
      pathMatch: 'full',
      canMatch: [featureOn('epochs'), familyOnly],
      loadChildren: () => import('../../features/epochs/plan/week.routes').then((m) => m.weekStartRoutes),
    },
  ];
}
