import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import schoolYearCss from '../../../styles/school-year.css' with { loader: 'file' };
import { afterLoading } from '../after-loading';
import { I18n } from '../i18n/i18n';
import { peopleDictionary } from '../people/people.i18n';
import { loadStyles } from '../styles';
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
      // Only the school admin starts again; the server refuses everybody else.
      { path: 'reset', loadComponent: () => import('./reset.page').then((m) => m.YearResetPage) },
    ],
  },
];
