import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import accountCss from '../../../styles/account.css' with { loader: 'file' };
import settingsCss from '../../../styles/settings.css' with { loader: 'file' };
import calendarsCss from '../../../styles/calendars-and-colours.css' with { loader: 'file' };
import themeStudioCss from '../../../styles/theme-studio.css' with { loader: 'file' };
import weekGridCss from '../../../styles/week-grid.css' with { loader: 'file' };
import { accountDictionary } from '../account/account.i18n';
import { devicesDictionary } from '../devices/devices.i18n';
import { I18n } from '../i18n/i18n';
import { peopleDictionary } from '../people/people.i18n';
import { loadStyles } from '../styles';
import { featureOn } from '../shell/features';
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
      styles: () => loadStyles(accountCss, settingsCss, themeStudioCss, calendarsCss, weekGridCss),
    },
    children: [
      { path: '', loadComponent: () => import('./settings.page').then((m) => m.SettingsPage) },
      { path: 'theme', loadComponent: () => import('./theme.page').then((m) => m.ThemePage) },
      // The shared tablets (slice 3A.5, board Devices).
      {
        path: 'devices',
        resolve: { texts: () => inject(I18n).register('devices', devicesDictionary) },
        loadComponent: () => import('../devices/devices.page').then((m) => m.DevicesPage),
      },
      // The kinds of visits and the time of their reminder (slice 7B.8, board SettingsDaily).
      { path: 'visits', loadChildren: () => import('../visits/visits.routes').then((m) => m.visitSettingsRoutes) },
      // How each level keeps its chores (issue 520, board ChoreList).
      { path: 'chores', loadChildren: () => import('../chores/chores.routes').then((m) => m.choreRulesRoutes) },
      // The form of the families (slice 9B.18, board FormSettings).
      {
        path: 'family-form',
        loadChildren: () => import('../family-form/form.routes').then((m) => m.formSettingsRoutes),
      },
      // What the school asks the families (slice 9B.20, board PermissionSettings).
      {
        path: 'permissions',
        loadChildren: () => import('../permissions/permissions.routes').then((m) => m.permissionSettingsRoutes),
      },
      // The documents of the school (slice 9B.47, board DocumentSettings).
      {
        path: 'documents',
        loadChildren: () => import('../documents/documents.routes').then((m) => m.documentSettingsRoutes),
      },
      // The templates of the letters, who signs and the own signature (slice 9B.49, board LetterSettings).
      {
        path: 'letters',
        loadChildren: () => import('../letters/letters.routes').then((m) => m.letterSettingsRoutes),
      },
      // The master data of the daily features (slice 6C.0), each only while its feature is on.
      {
        path: 'bus',
        canMatch: [featureOn('bus')],
        loadChildren: () => import('../../features/bus/bus.routes').then((m) => m.busSettingsRoutes),
      },
      {
        path: 'care',
        canMatch: [featureOn('care')],
        loadChildren: () => import('../../features/care/care.routes').then((m) => m.careSettingsRoutes),
      },
      {
        path: 'broadcasts',
        canMatch: [featureOn('safety')],
        loadChildren: () => import('../../features/safety/safety.routes').then((m) => m.safetySettingsRoutes),
      },
      {
        path: 'missing',
        canMatch: [featureOn('safety')],
        loadChildren: () => import('../../features/safety/safety.routes').then((m) => m.missingSettingsRoutes),
      },
      {
        path: 'check-in',
        canMatch: [featureOn('safety')],
        loadChildren: () => import('../../features/safety/safety.routes').then((m) => m.rollSettingsRoutes),
      },
      { path: 'time-windows', loadComponent: () => import('./time-windows.page').then((m) => m.TimeWindowsPage) },
    ],
  },
];
