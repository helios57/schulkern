import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import learningCss from '../../../styles/learning.css' with { loader: 'file' };
import { I18n } from '../../core/i18n/i18n';
import { familyOnly } from '../../core/people/office';
import { loadStyles } from '../../core/styles';
import { LearningApi } from './learning.api';
import { learningDictionary } from './learning.i18n';

/**
 * *Dokumente* of a family under /documents (slice 6B.3; boards Documents, YearReportFamily). A notice leads to the report itself: a teacher who
 * has a child at the school gets there in her view as a guardian.
 */
export const documentsRoutes: Routes = [
  {
    path: '',
    canMatch: [familyOnly],
    providers: [LearningApi],
    resolve: {
      texts: () => inject(I18n).register('learning', learningDictionary),
      styles: () => loadStyles(learningCss),
    },
    children: [
      {
        path: '',
        pathMatch: 'full',
        loadComponent: () => import('./documents.page').then((m) => m.DocumentsPage),
      },
      {
        path: 'year-reports/:student/:year',
        loadComponent: () => import('./family-report.page').then((m) => m.FamilyReportPage),
      },
    ],
  },
];
