import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import listsCss from '../../../styles/lists.css' with { loader: 'file' };
import { I18n } from '../i18n/i18n';
import { officeOnly } from '../people/office';
import { settingsDictionary } from '../settings/settings.i18n';
import { loadStyles } from '../styles';
import { ListsApi } from './lists.api';
import { listsDictionary } from './lists.i18n';

/** The lists of the children (REQ-CUST-GOV-049 to -051; boards ContactList and ContactRoles): every teacher's and the office's; the roles: the office's. */
export const listsRoutes: Routes = [
  {
    path: '',
    providers: [ListsApi],
    resolve: {
      texts: () => inject(I18n).register('lists', listsDictionary),
      styles: () => loadStyles(listsCss),
    },
    children: [
      { path: 'phones', loadComponent: () => import('./phones.page').then((m) => m.PhonesPage) },
      { path: 'classes', loadComponent: () => import('./class-list.page').then((m) => m.ClassListPage) },
      {
        path: 'roles',
        canMatch: [officeOnly],
        // The texts of a refused save.
        resolve: { settings: () => inject(I18n).register('settings', settingsDictionary) },
        loadComponent: () => import('./roles.page').then((m) => m.RolesPage),
      },
    ],
  },
];
