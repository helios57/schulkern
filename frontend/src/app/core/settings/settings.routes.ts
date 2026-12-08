import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import { I18n } from '../i18n/i18n';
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
    resolve: { texts: () => inject(I18n).register('settings', settingsDictionary) },
    children: [
      { path: '', loadComponent: () => import('./settings.page').then((m) => m.SettingsPage) },
      { path: 'time-windows', loadComponent: () => import('./time-windows.page').then((m) => m.TimeWindowsPage) },
    ],
  },
];
