import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import { I18n } from '../i18n/i18n';
import { SettingsApi } from './settings.api';
import { settingsDictionary } from './settings.i18n';

/** The school settings (slice 1B.1, board SettingsSchool), loaded lazily and only for the school admin. */
export const settingsRoutes: Routes = [
  {
    path: '',
    providers: [SettingsApi],
    resolve: { texts: () => inject(I18n).register('settings', settingsDictionary) },
    loadComponent: () => import('./settings.page').then((m) => m.SettingsPage),
  },
];
