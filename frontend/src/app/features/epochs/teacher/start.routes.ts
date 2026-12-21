import { CoachingAppointmentsApi } from '../coaching/coaching.api';
import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import { I18n } from '../../../core/i18n/i18n';
import { peopleDictionary } from '../../../core/people/people.i18n';
import { DecideApi } from '../decide/decide.api';
import { epochsDictionary } from '../epochs.i18n';
import { planDictionary } from '../plan/plan.i18n';
import { modulesDictionary } from './modules.i18n';
import { TeacherApi } from './teacher.api';

/**
 * The teacher's start page of the epochs feature (slice 2C.2, board TeacherWeek): it replaces the core start
 * page for a teacher while the feature is enabled (features.ts).
 */
export const teacherStartRoutes: Routes = [
  {
    path: '',
    providers: [TeacherApi, CoachingAppointmentsApi, DecideApi],
    resolve: {
      epochs: () => inject(I18n).register('epochs', epochsDictionary),
      plan: () => inject(I18n).register('plan', planDictionary),
      modules: () => inject(I18n).register('modules', modulesDictionary),
      people: () => inject(I18n).register('people', peopleDictionary),
    },
    children: [{ path: '', loadComponent: () => import('./week.page').then((m) => m.TeacherWeekPage) }],
  },
];
