import { Routes } from '@angular/router';
import { I18n } from '../../../core/i18n/i18n';
import { inject } from '@angular/core';
import { modulesDictionary } from '../teacher/modules.i18n';
import { planDictionary } from './plan.i18n';
import { PlanApi } from './plan.api';

/**
 * The student's plan under /plan (slice 2B.1, feature epochs): the week planner (board Planner). The
 * search list and the offering page join at /plan/search and /plan/offerings/:id with their slices.
 */
export const planRoutes: Routes = [
  {
    path: '',
    providers: [PlanApi],
    resolve: {
      texts: () => inject(I18n).register('plan', planDictionary),
      modules: () => inject(I18n).register('modules', modulesDictionary),
    },
    loadComponent: () => import('./planner.page').then((m) => m.PlannerPage),
  },
];
