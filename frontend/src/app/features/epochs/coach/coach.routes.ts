import { CoachingAppointmentsApi } from '../coaching/coaching.api';
import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import classesCss from '../../../../styles/classes.css' with { loader: 'file' };
import coachCss from '../../../../styles/coach.css' with { loader: 'file' };
import listsCss from '../../../../styles/lists.css' with { loader: 'file' };
import overviewCss from '../../../../styles/plan-overview.css' with { loader: 'file' };
import planCss from '../../../../styles/plan.css' with { loader: 'file' };
import reportsCss from '../../../../styles/reports.css' with { loader: 'file' };
import requestsCss from '../../../../styles/requests.css' with { loader: 'file' };
import subjectColoursCss from '../../../../styles/subject-colours.css' with { loader: 'file' };
import teacherCss from '../../../../styles/teacher.css' with { loader: 'file' };
import { afterLoading } from '../../../core/after-loading';
import { I18n } from '../../../core/i18n/i18n';
import { peopleDictionary } from '../../../core/people/people.i18n';
import { listsDictionary } from '../../../core/lists/lists.i18n';
import { officeOrTeacher, teacherOrAdmin } from '../../../core/people/office';
import { loadStyles } from '../../../core/styles';
import { adminOnly } from '../../../core/settings/admin';
import { DecideApi } from '../decide/decide.api';
import { epochsDictionary } from '../epochs.i18n';
import { planDictionary } from '../plan/plan.i18n';
import { modulesDictionary } from '../teacher/modules.i18n';
import { SelfModuleApi } from '../plan/self-module.api';
import { SchoolGrids } from '../plan/school-grids';
import type { CoachReportsPage } from '../reports/coach-reports.page';
import { reportsDictionary } from '../reports/reports.i18n';
import { CoachApi } from './coach.api';
import { PlanOverviewApi } from './plan-overview.api';

/**
 * The coach's plans under /coachees (feature epochs; slice 2C.1, board CoachPlans): a teacher's view, and the
 * review of a self module under /coachees/self-modules/:id (slice 2D.1, board SelfModuleReview), which the school
 * admin opens too: she decides a self module like the coach (slice 2D.8).
 */
export const coachRoutes: Routes = [
  {
    path: 'self-modules/:id',
    canMatch: [adminOnly],
    providers: [SelfModuleApi],
    resolve: {
      epochs: () => inject(I18n).register('epochs', epochsDictionary),
      plan: () => inject(I18n).register('plan', planDictionary),
      modules: () => inject(I18n).register('modules', modulesDictionary),
      people: () => inject(I18n).register('people', peopleDictionary),
      styles: () => loadStyles(planCss),
    },
    loadComponent: () => import('./self-module-review.page').then((m) => m.SelfModuleReviewPage),
  },
  // The statistics of the coachees (slice 2G.3, board CoachReports): a coach, her deputy, and the school admin for every coach.
  {
    path: 'reports',
    canMatch: [teacherOrAdmin],
    // A remark that is typed and not saved is asked for.
    canDeactivate: [afterLoading((page: CoachReportsPage | null) => page?.mayLeave() ?? true)],
    resolve: {
      // The choice between two texts (sk-draft-conflict).
      epochs: () => inject(I18n).register('epochs', epochsDictionary),
      reports: () => inject(I18n).register('reports', reportsDictionary),
      // The names of the grades (*Ganze Schule*).
      people: () => inject(I18n).register('people', peopleDictionary),
      modules: () => inject(I18n).register('modules', modulesDictionary),
      // The filter by site and level.
      lists: () => inject(I18n).register('lists', listsDictionary),
      styles: () => loadStyles(planCss, reportsCss, listsCss),
    },
    loadComponent: () => import('../reports/coach-reports.page').then((m) => m.CoachReportsPage),
  },
  // The week plans of many children (issue 457, board PlanOverview): a coach, and the office for every child.
  {
    path: 'overview',
    canMatch: [officeOrTeacher],
    providers: [PlanOverviewApi],
    resolve: {
      epochs: () => inject(I18n).register('epochs', epochsDictionary),
      // The states of a self module.
      plan: () => inject(I18n).register('plan', planDictionary),
      // The names of the weekdays, and the filter by site and level.
      modules: () => inject(I18n).register('modules', modulesDictionary),
      lists: () => inject(I18n).register('lists', listsDictionary),
      styles: () => loadStyles(listsCss, overviewCss),
    },
    loadComponent: () => import('./plan-overview.page').then((m) => m.PlanOverviewPage),
  },
  // The school admin opens the plan of a student from the statistics, for example to read her feedback; she coaches nobody.
  {
    path: '',
    canMatch: [teacherOrAdmin],
    providers: [CoachApi, CoachingAppointmentsApi, DecideApi, SelfModuleApi, SchoolGrids],
    resolve: {
      epochs: () => inject(I18n).register('epochs', epochsDictionary),
      plan: () => inject(I18n).register('plan', planDictionary),
      modules: () => inject(I18n).register('modules', modulesDictionary),
      people: () => inject(I18n).register('people', peopleDictionary),
      styles: () => loadStyles(subjectColoursCss, planCss, coachCss, teacherCss, requestsCss, classesCss),
    },
    children: [
      { path: '', pathMatch: 'full', loadComponent: () => import('./coach.page').then((m) => m.CoachPage) },
      // The review of a self module (slice 2D.1, board SelfModuleReview).
      {
        path: 'self-modules/:id',
        loadComponent: () => import('./self-module-review.page').then((m) => m.SelfModuleReviewPage),
      },
    ],
  },
];
