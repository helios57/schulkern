import { CoachingAppointmentsApi } from '../coaching/coaching.api';
import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import personCalendarsCss from '../../../../styles/person-calendars.css' with { loader: 'file' };
import planCss from '../../../../styles/plan.css' with { loader: 'file' };
import subjectColoursCss from '../../../../styles/subject-colours.css' with { loader: 'file' };
import familyCss from '../../../../styles/family.css' with { loader: 'file' };
import { familyDictionary } from '../../../core/family/family.i18n';
import { I18n } from '../../../core/i18n/i18n';
import { peopleDictionary } from '../../../core/people/people.i18n';
import { loadStyles } from '../../../core/styles';
import { modulesDictionary } from '../teacher/modules.i18n';
import { PlanApi } from './plan.api';
import { SchoolGrids } from './school-grids';
import { planDictionary } from './plan.i18n';

/**
 * The start page of a student and of a guardian while the epochs feature is on (slice 2C.4, board
 * MyWeek): *Meine Woche* replaces the core start page (features.ts).
 */
export const weekStartRoutes: Routes = [
  {
    path: '',
    providers: [PlanApi, CoachingAppointmentsApi, SchoolGrids],
    resolve: {
      plan: () => inject(I18n).register('plan', planDictionary),
      modules: () => inject(I18n).register('modules', modulesDictionary),
      people: () => inject(I18n).register('people', peopleDictionary),
      family: () => inject(I18n).register('family', familyDictionary),
      styles: () => loadStyles(personCalendarsCss, subjectColoursCss, planCss, familyCss),
    },
    children: [{ path: '', loadComponent: () => import('./week.page').then((m) => m.MyWeekPage) }],
  },
];
