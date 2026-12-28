import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import choresCss from '../../../styles/chores.css' with { loader: 'file' };
import dailyCss from '../../../styles/daily.css' with { loader: 'file' };
import listsCss from '../../../styles/lists.css' with { loader: 'file' };
import { afterLoading } from '../after-loading';
import { I18n } from '../i18n/i18n';
import { listsDictionary } from '../lists/lists.i18n';
import { settingsDictionary } from '../settings/settings.i18n';
import { loadStyles } from '../styles';
import { ChoresApi } from './chores.api';
import { choresDictionary } from './chores.i18n';

const mayLeave = afterLoading((page: { mayLeave(): Promise<boolean> | boolean } | null) => page?.mayLeave() ?? true);

const texts = {
  chores: () => inject(I18n).register('chores', choresDictionary),
  lists: () => inject(I18n).register('lists', listsDictionary),
  // The save note speaks with the texts of the settings.
  settings: () => inject(I18n).register('settings', settingsDictionary),
  styles: () => loadStyles(dailyCss, listsCss, choresCss),
};

/** The chore lists of the team, under /chores (board ChoreList). */
export const choresRoutes: Routes = [
  {
    path: '',
    pathMatch: 'full',
    providers: [ChoresApi],
    resolve: texts,
    canDeactivate: [mayLeave],
    loadComponent: () => import('./chores.page').then((m) => m.ChoresPage),
  },
];

/** The chores of a family, under /chores/mine. */
export const myChoresRoutes: Routes = [
  {
    path: '',
    pathMatch: 'full',
    providers: [ChoresApi],
    resolve: texts,
    loadComponent: () => import('./my-chores.page').then((m) => m.MyChoresPage),
  },
];

/** The rules of the levels, under /settings/chores. */
export const choreRulesRoutes: Routes = [
  {
    path: '',
    pathMatch: 'full',
    providers: [ChoresApi],
    resolve: texts,
    canDeactivate: [mayLeave],
    loadComponent: () => import('./chore-rules.page').then((m) => m.ChoreRulesPage),
  },
];
