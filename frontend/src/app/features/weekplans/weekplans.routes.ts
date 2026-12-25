import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import { Role } from '../../../gen/schulkern/core/v1/session';
import listsCss from '../../../styles/lists.css' with { loader: 'file' };
import weekplansCss from '../../../styles/weekplans.css' with { loader: 'file' };
import { afterLoading } from '../../core/after-loading';
import { I18n } from '../../core/i18n/i18n';
import { listsDictionary } from '../../core/lists/lists.i18n';
import { familyStart, teacherOrAdmin, viewFor, viewIs } from '../../core/people/office';
import { adminOnly } from '../../core/settings/admin';
import { settingsDictionary } from '../../core/settings/settings.i18n';
import { loadStyles } from '../../core/styles';
import { WeekPlansApi } from './weekplans.api';
import { weekplansDictionary } from './weekplans.i18n';

/** Asks before something typed is lost. */
const mayLeave = afterLoading((page: { mayLeave(): Promise<boolean> | boolean } | null) => page?.mayLeave() ?? true);

/** Who reads the plans at the school. */
const staff = (role: Role) =>
  role === Role.ROLE_TEACHER || role === Role.ROLE_CARE_STAFF || role === Role.ROLE_SCHOOL_ADMIN;

/** *Wochenplan* under /week-plans (issue 518; boards WeekTasks, WeekTaskPlan, WeekTaskForm, WeekTaskLevels), loaded only while the feature is on. */
export const weekplansRoutes: Routes = [
  {
    path: '',
    providers: [WeekPlansApi],
    resolve: {
      texts: () => inject(I18n).register('weekplans', weekplansDictionary),
      lists: () => inject(I18n).register('lists', listsDictionary),
      // The save note speaks with the texts of the settings.
      settings: () => inject(I18n).register('settings', settingsDictionary),
      styles: () => loadStyles(weekplansCss, listsCss),
    },
    children: [
      {
        path: '',
        pathMatch: 'full',
        canMatch: [familyStart],
        canDeactivate: [mayLeave],
        loadComponent: () => import('./child.page').then((m) => m.WeekPlanChildPage),
      },
      {
        path: '',
        pathMatch: 'full',
        canMatch: [viewIs(staff)],
        canDeactivate: [mayLeave],
        loadComponent: () => import('./overview.page').then((m) => m.WeekPlansPage),
      },
      {
        path: 'levels',
        canMatch: [adminOnly],
        canDeactivate: [mayLeave],
        loadComponent: () => import('./levels.page').then((m) => m.WeekPlanLevelsPage),
      },
      {
        path: 'child/:student',
        canMatch: [viewFor(staff)],
        canDeactivate: [mayLeave],
        loadComponent: () => import('./child.page').then((m) => m.WeekPlanChildPage),
      },
      {
        path: 'child/:student/form',
        canMatch: [teacherOrAdmin],
        canDeactivate: [mayLeave],
        loadComponent: () => import('./form.page').then((m) => m.WeekPlanFormPage),
      },
    ],
  },
];
