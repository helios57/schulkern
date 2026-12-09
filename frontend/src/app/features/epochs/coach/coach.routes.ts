import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import { I18n } from '../../../core/i18n/i18n';
import { peopleDictionary } from '../../../core/people/people.i18n';
import { teacherOnly } from '../../../core/people/office';
import { DecideApi } from '../decide/decide.api';
import { epochsDictionary } from '../epochs.i18n';
import { planDictionary } from '../plan/plan.i18n';
import { modulesDictionary } from '../teacher/modules.i18n';
import { CoachApi } from './coach.api';

/** The coach's plans under /coachees (feature epochs; slice 2C.1, board CoachPlans): a teacher's view. */
export const coachRoutes: Routes = [
  {
    path: '',
    canMatch: [teacherOnly],
    providers: [CoachApi, DecideApi],
    resolve: {
      epochs: () => inject(I18n).register('epochs', epochsDictionary),
      plan: () => inject(I18n).register('plan', planDictionary),
      modules: () => inject(I18n).register('modules', modulesDictionary),
      people: () => inject(I18n).register('people', peopleDictionary),
    },
    children: [{ path: '', loadComponent: () => import('./coach.page').then((m) => m.CoachPage) }],
  },
];
