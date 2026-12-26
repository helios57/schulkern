import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import dailyCss from '../../../styles/daily.css' with { loader: 'file' };
import listsCss from '../../../styles/lists.css' with { loader: 'file' };
import { afterLoading } from '../../core/after-loading';
import { I18n } from '../../core/i18n/i18n';
import { listsDictionary } from '../../core/lists/lists.i18n';
import { guardianOnly, officeOrTeacher } from '../../core/people/office';
import { settingsDictionary } from '../../core/settings/settings.i18n';
import { loadStyles } from '../../core/styles';
import { AbsencesApi } from './absences.api';
import { absencesDictionary } from './absences.i18n';

const shared = { path: '', pathMatch: 'full' as const, providers: [AbsencesApi] };
const texts = {
  absences: () => inject(I18n).register('absences', absencesDictionary),
  // The save note speaks with the texts of the settings.
  settings: () => inject(I18n).register('settings', settingsDictionary),
};

const mayLeave = afterLoading((page: { mayLeave(): Promise<boolean> | boolean } | null) => page?.mayLeave() ?? true);

/** The absences, under /absences: a guardian reports (slice 6C.1), the teachers and the office read the day (slice 6C.2). */
export const absencesRoutes: Routes = [
  {
    ...shared,
    resolve: { ...texts, styles: () => loadStyles(dailyCss) },
    canMatch: [officeOrTeacher],
    canDeactivate: [mayLeave],
    loadComponent: () => import('./day.page').then((m) => m.AbsenceDayPage),
  },
  {
    ...shared,
    resolve: { ...texts, styles: () => loadStyles(dailyCss) },
    canMatch: [guardianOnly],
    canDeactivate: [mayLeave],
    loadComponent: () => import('./family.page').then((m) => m.FamilyAbsencesPage),
  },
  {
    path: 'week',
    providers: [AbsencesApi],
    resolve: {
      absences: texts.absences,
      lists: () => inject(I18n).register('lists', listsDictionary),
      styles: () => loadStyles(dailyCss, listsCss),
    },
    canMatch: [officeOrTeacher],
    loadComponent: () => import('./week.page').then((m) => m.AbsenceWeekPage),
  },
  // Whoever has no page here (a student) goes to her start page instead of an empty one.
  { path: '', pathMatch: 'full', redirectTo: '/' },
];
