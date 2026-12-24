import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import dailyCss from '../../../styles/daily.css' with { loader: 'file' };
import settingsCss from '../../../styles/settings.css' with { loader: 'file' };
import { afterLoading } from '../../core/after-loading';
import { I18n } from '../../core/i18n/i18n';
import { officeOnly } from '../../core/people/office';
import { settingsDictionary } from '../../core/settings/settings.i18n';
import { loadStyles } from '../../core/styles';
import { BusApi } from './bus.api';
import { busDictionary } from './bus.i18n';

const providers = [BusApi];
const texts = () => inject(I18n).register('bus', busDictionary);

const mayLeave = afterLoading((page: { mayLeave(): Promise<boolean> | boolean } | null) => page?.mayLeave() ?? true);

/** Who rides when, under /bus (slice 6C.0): the office. */
export const busRoutes: Routes = [
  {
    path: '',
    pathMatch: 'full',
    canMatch: [officeOnly],
    providers,
    resolve: {
      bus: texts,
      styles: () => loadStyles(dailyCss),
      // The save note speaks with the texts of the settings.
      settings: () => inject(I18n).register('settings', settingsDictionary),
    },
    canDeactivate: [mayLeave],
    loadComponent: () => import('./riders.page').then((m) => m.BusRidersPage),
  },
];

/** The lines, under /settings/bus. */
export const busSettingsRoutes: Routes = [
  {
    path: '',
    providers,
    resolve: { bus: texts, styles: () => loadStyles(dailyCss, settingsCss) },
    canDeactivate: [mayLeave],
    loadComponent: () => import('./routes.page').then((m) => m.BusRoutesPage),
  },
];
