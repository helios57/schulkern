import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import schedulesCss from '../../../styles/schedules.css' with { loader: 'file' };
import familyCss from '../../../styles/family.css' with { loader: 'file' };
import { familyDictionary } from '../../core/family/family.i18n';
import { I18n } from '../../core/i18n/i18n';
import { familyOnly } from '../../core/people/office';
import { adminOnly } from '../../core/settings/admin';
import { loadStyles } from '../../core/styles';
import { SchedulesApi } from './schedules.api';
import { schedulesDictionary } from './schedules.i18n';

/** The half-days under /half-days (milestone 5B; boards Schedule and ScheduleDecision), loaded only while the feature schedules is on. */
export const schedulesRoutes: Routes = [
  {
    path: '',
    providers: [SchedulesApi],
    resolve: {
      texts: () => inject(I18n).register('schedules', schedulesDictionary),
      family: () => inject(I18n).register('family', familyDictionary),
      styles: () => loadStyles(schedulesCss, familyCss),
    },
    children: [
      {
        path: '',
        pathMatch: 'full',
        canMatch: [familyOnly],
        loadComponent: () => import('./schedule.page').then((m) => m.SchedulePage),
      },
      {
        path: 'requests',
        canMatch: [adminOnly],
        loadComponent: () => import('./decision.page').then((m) => m.ScheduleDecisionPage),
      },
    ],
  },
];
