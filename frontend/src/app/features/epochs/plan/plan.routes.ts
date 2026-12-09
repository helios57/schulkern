import { Routes } from '@angular/router';
import { I18n } from '../../../core/i18n/i18n';
import { inject } from '@angular/core';
import { modulesDictionary } from '../teacher/modules.i18n';
import { planDictionary } from './plan.i18n';
import { PlanApi } from './plan.api';

/**
 * The student's plan under /plan (feature epochs): the week planner (slice 2B.1, board Planner) and the
 * search list at /plan/search (slice 2B.2, board Browse); the offering page joins at /plan/offerings/:id
 * with its slice. Both pages share one PlanApi, which keeps the filters of the search list while the
 * student is in the planner.
 */
export const planRoutes: Routes = [
  {
    path: '',
    providers: [PlanApi],
    resolve: {
      texts: () => inject(I18n).register('plan', planDictionary),
      modules: () => inject(I18n).register('modules', modulesDictionary),
    },
    children: [
      { path: '', loadComponent: () => import('./planner.page').then((m) => m.PlannerPage) },
      { path: 'search', loadComponent: () => import('./browse.page').then((m) => m.BrowsePage) },
    ],
  },
];
