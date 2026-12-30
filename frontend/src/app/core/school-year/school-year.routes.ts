import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import datesCss from '../../../styles/dates.css' with { loader: 'file' };
import listsCss from '../../../styles/lists.css' with { loader: 'file' };
import schoolYearCss from '../../../styles/school-year.css' with { loader: 'file' };
import { afterLoading } from '../after-loading';
import { I18n } from '../i18n/i18n';
import { peopleDictionary } from '../people/people.i18n';
import { loadStyles } from '../styles';
import { DatesApi } from '../dates/dates.api';
import { datesDictionary } from '../dates/dates.i18n';
import { listsDictionary } from '../lists/lists.i18n';
import { adminOnly } from '../settings/admin';
import { settingsDictionary } from '../settings/settings.i18n';
import { SchoolYearApi } from './school-year.api';
import { schoolYearDictionary } from './school-year.i18n';

/** A form with something typed asks before it is lost. */
const mayLeave = afterLoading((page: { mayLeave(): Promise<boolean> | boolean } | null) => page?.mayLeave() ?? true);

/** /school-year: the next school year in preparation (board Rollover, slice 11A.2a), for the office's view. */
export const schoolYearRoutes: Routes = [
  {
    path: '',
    providers: [SchoolYearApi],
    resolve: {
      texts: () => inject(I18n).register('schoolyear', schoolYearDictionary),
      // The names of the grades are the people's.
      people: () => inject(I18n).register('people', peopleDictionary),
      styles: () => loadStyles(schoolYearCss),
    },
    children: [
      {
        path: '',
        pathMatch: 'full',
        canDeactivate: [mayLeave],
        loadComponent: () => import('./school-year.page').then((m) => m.SchoolYearPage),
      },
      { path: 'children', loadComponent: () => import('./children.page').then((m) => m.YearChildrenPage) },
      {
        path: 'children/new',
        canDeactivate: [mayLeave],
        loadComponent: () => import('./child-new.page').then((m) => m.YearChildNewPage),
      },
      {
        path: 'children/:id',
        canDeactivate: [mayLeave],
        loadComponent: () => import('./child.page').then((m) => m.YearChildPage),
      },
      {
        path: 'settings',
        canMatch: [adminOnly],
        canDeactivate: [mayLeave],
        // The words of a refused save.
        resolve: { settings: () => inject(I18n).register('settings', settingsDictionary) },
        loadComponent: () => import('./settings.page').then((m) => m.YearSettingsPage),
      },
      // The coaches or the classes early for the team (board DatesPreview; UJ-07.S41): the page of the dates with children.
      {
        path: 'team/:part',
        canMatch: [adminOnly],
        canDeactivate: [mayLeave],
        providers: [DatesApi],
        resolve: {
          dates: () => inject(I18n).register('dates', datesDictionary),
          lists: () => inject(I18n).register('lists', listsDictionary),
          settings: () => inject(I18n).register('settings', settingsDictionary),
          datesStyles: () => loadStyles(datesCss, listsCss),
        },
        loadComponent: () => import('../dates/part.page').then((m) => m.PartPage),
      },
      // Only the school admin removes a year; the server refuses everybody else.
      { path: 'remove', loadComponent: () => import('./remove.page').then((m) => m.YearRemovePage) },
    ],
  },
];
