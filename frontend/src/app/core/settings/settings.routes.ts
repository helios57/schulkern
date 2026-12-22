import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import { accountDictionary } from '../account/account.i18n';
import { I18n } from '../i18n/i18n';
import { peopleDictionary } from '../people/people.i18n';
import { SettingsApi } from './settings.api';
import { settingsDictionary } from './settings.i18n';

/**
 * The school settings (slices 1B.1 and 1B.2, boards SettingsSchool and TimeWindows), loaded lazily and
 * only for the school admin. Both pages share the settings they read.
 */
export const settingsRoutes: Routes = [
  {
    path: '',
    providers: [SettingsApi],
    // The grade labels of the people dictionary name the grades in the levels card (slice 1D.16).
    resolve: {
      texts: () => inject(I18n).register('settings', settingsDictionary),
      people: () => inject(I18n).register('people', peopleDictionary),
      // The texts of a personal API key (slice 1D.20) name the keys of the school in the card API-Zugang.
      account: () => inject(I18n).register('account', accountDictionary),
    },
    children: [
      { path: '', loadComponent: () => import('./settings.page').then((m) => m.SettingsPage) },
      { path: 'theme', loadComponent: () => import('./theme.page').then((m) => m.ThemePage) },
      { path: 'time-windows', loadComponent: () => import('./time-windows.page').then((m) => m.TimeWindowsPage) },
    ],
  },
];
