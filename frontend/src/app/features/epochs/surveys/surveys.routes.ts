import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import surveysCss from '../../../../styles/surveys.css' with { loader: 'file' };
import { I18n } from '../../../core/i18n/i18n';
import { familyOnly, teacherOnly, teacherOrAdmin } from '../../../core/people/office';
import { adminOnly } from '../../../core/settings/admin';
import { settingsDictionary } from '../../../core/settings/settings.i18n';
import { loadStyles } from '../../../core/styles';
import { SurveysApi } from './surveys.api';
import { surveyDictionary } from './surveys.i18n';

/**
 * The anonymous surveys under /surveys (slice 2H.1, feature epochs): the school admin's page (board SurveyAdmin), the open surveys of a
 * student or a guardian and their form (board SurveyAnswer), and the results for teachers and the school admin (board SurveyResults).
 */
export const surveysRoutes: Routes = [
  {
    path: '',
    providers: [SurveysApi],
    resolve: {
      texts: () => inject(I18n).register('survey', surveyDictionary),
      settings: () => inject(I18n).register('settings', settingsDictionary),
      styles: () => loadStyles(surveysCss),
    },
    children: [
      {
        path: '',
        pathMatch: 'full',
        canMatch: [adminOnly],
        loadComponent: () => import('./admin.page').then((m) => m.SurveyAdminPage),
      },
      {
        path: '',
        pathMatch: 'full',
        canMatch: [teacherOnly],
        loadComponent: () => import('./results-list.page').then((m) => m.SurveyResultsListPage),
      },
      {
        path: '',
        pathMatch: 'full',
        canMatch: [familyOnly],
        loadComponent: () => import('./mine.page').then((m) => m.MySurveysPage),
      },
      {
        path: 'results',
        canMatch: [teacherOrAdmin],
        loadComponent: () => import('./results-list.page').then((m) => m.SurveyResultsListPage),
      },
      {
        path: 'results/:survey',
        canMatch: [teacherOrAdmin],
        loadComponent: () => import('./results.page').then((m) => m.SurveyResultsPage),
      },
      {
        path: 'answer/:survey/:student',
        canMatch: [familyOnly],
        loadComponent: () => import('./answer.page').then((m) => m.SurveyAnswerPage),
      },
    ],
  },
];
