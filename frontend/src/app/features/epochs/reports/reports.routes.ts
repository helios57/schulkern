import planCss from '../../../../styles/plan.css' with { loader: 'file' };
import reportsCss from '../../../../styles/reports.css' with { loader: 'file' };
import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import { I18n } from '../../../core/i18n/i18n';
import { teacherOrAdmin } from '../../../core/people/office';
import { loadStyles } from '../../../core/styles';
import { modulesDictionary } from '../teacher/modules.i18n';
import { reportsDictionary } from './reports.i18n';

/** /reports/:student (feature epochs, slice 2G.2; board Reports): the report of a student, read-only, for a teacher and the school admin. */
export const reportsRoutes: Routes = [
  {
    path: ':student',
    canMatch: [teacherOrAdmin],
    resolve: {
      reports: () => inject(I18n).register('reports', reportsDictionary),
      modules: () => inject(I18n).register('modules', modulesDictionary),
      styles: () => loadStyles(planCss, reportsCss),
    },
    loadComponent: () => import('./report.page').then((m) => m.ReportPage),
  },
];
