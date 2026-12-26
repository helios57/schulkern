import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import datesCss from '../../../styles/dates.css' with { loader: 'file' };
import personCalendarsCss from '../../../styles/person-calendars.css' with { loader: 'file' };
import listsCss from '../../../styles/lists.css' with { loader: 'file' };
import { afterLoading } from '../after-loading';
import { I18n } from '../i18n/i18n';
import { listsDictionary } from '../lists/lists.i18n';
import { officeOnly } from '../people/office';
import { adminOnly } from '../settings/admin';
import { settingsDictionary } from '../settings/settings.i18n';
import { loadStyles } from '../styles';
import { DatesApi } from './dates.api';
import { datesDictionary } from './dates.i18n';

const mayLeave = afterLoading((page: { mayLeave(): Promise<boolean> | boolean } | null) => page?.mayLeave() ?? true);

/** The dates of the school year (REQ-CUST-COMM-020 to -024, -030, REQ-CUST-GOV-079; boards Dates, DatesPreview, DateKinds, DateLetters, DateLetter, DateImport): the list for everyone signed in, the kinds for the
 * school admin, the letters and the calendar file for the office. */
export const datesRoutes: Routes = [
  {
    path: '',
    providers: [DatesApi],
    resolve: {
      texts: () => inject(I18n).register('dates', datesDictionary),
      // The filter by site and level, and the words of a refused save.
      lists: () => inject(I18n).register('lists', listsDictionary),
      settings: () => inject(I18n).register('settings', settingsDictionary),
      styles: () => loadStyles(datesCss, listsCss, personCalendarsCss),
    },
    children: [
      {
        path: '',
        pathMatch: 'full',
        canDeactivate: [mayLeave],
        loadComponent: () => import('./dates.page').then((m) => m.DatesPage),
      },
      {
        path: 'kinds',
        canMatch: [adminOnly],
        loadComponent: () => import('./kinds.page').then((m) => m.DateKindsPage),
      },
      {
        path: 'preview',
        canMatch: [adminOnly],
        canDeactivate: [mayLeave],
        loadComponent: () => import('./preview.page').then((m) => m.DatesPreviewPage),
      },
      {
        path: 'letters',
        canMatch: [officeOnly],
        loadComponent: () => import('./letters.page').then((m) => m.DateLettersPage),
      },
      {
        path: 'letters/view',
        canMatch: [officeOnly],
        canDeactivate: [mayLeave],
        loadComponent: () => import('./letter.page').then((m) => m.DateLetterPage),
      },
      {
        path: 'import',
        canMatch: [officeOnly],
        loadComponent: () => import('./import.page').then((m) => m.HolidayFilePage),
      },
    ],
  },
];
