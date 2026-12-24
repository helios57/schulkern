import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import dailyCss from '../../../styles/daily.css' with { loader: 'file' };
import { afterLoading } from '../after-loading';
import { I18n } from '../i18n/i18n';
import { settingsDictionary } from '../settings/settings.i18n';
import { loadStyles } from '../styles';
import { VisitsApi } from './visits.api';
import { visitsDictionary } from './visits.i18n';

const mayLeave = afterLoading((page: { mayLeave(): Promise<boolean> | boolean } | null) => page?.mayLeave() ?? true);

const texts = {
  visits: () => inject(I18n).register('visits', visitsDictionary),
  // The save note speaks with the texts of the settings.
  settings: () => inject(I18n).register('settings', settingsDictionary),
  styles: () => loadStyles(dailyCss),
};

/** The announced visits, under /visits (slice 7B.8, board Visits). */
export const visitsRoutes: Routes = [
  {
    path: '',
    pathMatch: 'full',
    providers: [VisitsApi],
    resolve: texts,
    canDeactivate: [mayLeave],
    loadComponent: () => import('./visits.page').then((m) => m.VisitsPage),
  },
];

/** The kinds of visits and the time of their reminder, under /settings/visits (board SettingsDaily). */
export const visitSettingsRoutes: Routes = [
  {
    path: '',
    pathMatch: 'full',
    providers: [VisitsApi],
    resolve: texts,
    canDeactivate: [mayLeave],
    loadComponent: () => import('./visit-settings.page').then((m) => m.VisitSettingsPage),
  },
];
