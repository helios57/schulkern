import { CoachingAppointmentsApi } from '../coaching/coaching.api';
import { Routes } from '@angular/router';
import epochsCss from '../../../../styles/epochs.css' with { loader: 'file' };
import modulesCss from '../../../../styles/modules.css' with { loader: 'file' };
import planCss from '../../../../styles/plan.css' with { loader: 'file' };
import reportsCss from '../../../../styles/reports.css' with { loader: 'file' };
import subjectColoursCss from '../../../../styles/subject-colours.css' with { loader: 'file' };
import { I18n } from '../../../core/i18n/i18n';
import { inject } from '@angular/core';
import { reportsDictionary } from '../reports/reports.i18n';
import { peopleDictionary } from '../../../core/people/people.i18n';
import { loadStyles } from '../../../core/styles';
import { modulesDictionary } from '../teacher/modules.i18n';
import { planDictionary } from './plan.i18n';
import { MyCompletionsApi } from './my-completions.api';
import { PlanApi } from './plan.api';
import { reflectionDictionary } from './reflection.i18n';
import { SchoolGrids } from './school-grids';
import { SelfModuleApi } from './self-module.api';

/**
 * The student's plan under /plan (feature epochs): the week planner (slice 2B.1, board Planner) and the
 * search list at /plan/search (slice 2B.2, board Browse); the offering page at /plan/offerings/:id (slice
 * 2B.3, board OfferingInfo), the self module at /plan/self-module (slice 2D.1, board SelfModule), the completions at /plan/completions
 * (slice 2F.3, board Completions) and the self-reflection at /plan/reflection/:enrolment (board SelfReflection). The pages share one PlanApi, which keeps the filters of the search list while
 * the student is in the planner or on an offering page.
 */
export const planRoutes: Routes = [
  {
    path: '',
    providers: [PlanApi, CoachingAppointmentsApi, SelfModuleApi, SchoolGrids, MyCompletionsApi],
    resolve: {
      texts: () => inject(I18n).register('plan', planDictionary),
      modules: () => inject(I18n).register('modules', modulesDictionary),
      people: () => inject(I18n).register('people', peopleDictionary),
      styles: () => loadStyles(subjectColoursCss, epochsCss, planCss, modulesCss),
    },
    children: [
      { path: '', loadComponent: () => import('./planner.page').then((m) => m.PlannerPage) },
      { path: 'search', loadComponent: () => import('./browse.page').then((m) => m.BrowsePage) },
      // The self module of the student (slice 2D.1, board SelfModule): a new proposal, or one by its ID.
      { path: 'self-module', loadComponent: () => import('./self-module.page').then((m) => m.SelfModulePage) },
      { path: 'self-module/:id', loadComponent: () => import('./self-module.page').then((m) => m.SelfModulePage) },
      // The completions of the student (slice 2F.3, board Completions) and the self-reflection of one enrolment (board SelfReflection).
      { path: 'completions', loadComponent: () => import('./my-completions.page').then((m) => m.MyCompletionsPage) },
      // The report of an epoch (slice 2G.1, board Reports).
      {
        path: 'report',
        resolve: {
          reports: () => inject(I18n).register('reports', reportsDictionary),
          reportStyles: () => loadStyles(reportsCss),
        },
        loadComponent: () => import('../reports/report.page').then((m) => m.ReportPage),
      },
      // The weekly and epoch reflection (slice 2F.4, board SelfReflection).
      {
        path: 'reflections',
        resolve: { reflection: () => inject(I18n).register('reflection', reflectionDictionary) },
        loadComponent: () => import('./reflections.page').then((m) => m.ReflectionsPage),
      },
      {
        path: 'reflection/:enrolment',
        loadComponent: () => import('./my-reflection.page').then((m) => m.MyReflectionPage),
      },
      {
        path: 'offerings/:id',
        loadComponent: () => import('./offering-info.page').then((m) => m.OfferingInfoPage),
      },
    ],
  },
];
