import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import learningCss from '../../../styles/learning.css' with { loader: 'file' };
import { Role } from '../../../gen/schulkern/core/v1/session';
import { afterLoading } from '../../core/after-loading';
import { I18n } from '../../core/i18n/i18n';
import { officeView, viewFor } from '../../core/people/office';
import { peopleDictionary } from '../../core/people/people.i18n';
import { adminOnly } from '../../core/settings/admin';
import { loadStyles } from '../../core/styles';
import { LearningApi } from './learning.api';
import { learningDictionary } from './learning.i18n';
import { Leaving, leaveLearning } from './leave';

/** The views that have reports: a teacher, care staff and the office; the server decides which report. */
const staffOnly = viewFor((role) => officeView(role) || role === Role.ROLE_TEACHER || role === Role.ROLE_CARE_STAFF);

/** The year reports under /year-reports (milestone 6B; boards YearReports, YearReport, YearReportTemplate), loaded only while the feature learning is on. */
export const learningRoutes: Routes = [
  {
    path: '',
    canMatch: [staffOnly],
    providers: [LearningApi, Leaving],
    resolve: {
      texts: () => inject(I18n).register('learning', learningDictionary),
      // The names of the grades.
      people: () => inject(I18n).register('people', peopleDictionary),
      styles: () => loadStyles(learningCss),
    },
    children: [
      {
        path: '',
        pathMatch: 'full',
        loadComponent: () => import('./reports.page').then((m) => m.YearReportsPage),
      },
      {
        path: 'templates',
        canMatch: [adminOnly],
        children: [
          {
            path: '',
            pathMatch: 'full',
            loadComponent: () => import('./templates.page').then((m) => m.YearReportTemplatesPage),
          },
          {
            path: ':templateId',
            canDeactivate: [afterLoading(leaveLearning)],
            // The tabs stand in the address: the browser's Back changes them too, and asks as well.
            runGuardsAndResolvers: 'paramsOrQueryParamsChange',
            loadComponent: () => import('./template.page').then((m) => m.YearReportTemplatePage),
          },
        ],
      },
      {
        path: 'open',
        canDeactivate: [leaveLearning],
        loadComponent: () => import('./open.page').then((m) => m.OpenFieldsPage),
      },
      {
        path: ':studentId',
        canDeactivate: [afterLoading(leaveLearning)],
        runGuardsAndResolvers: 'paramsOrQueryParamsChange',
        loadComponent: () => import('./report.page').then((m) => m.YearReportPage),
      },
    ],
  },
];
