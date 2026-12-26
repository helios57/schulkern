import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import formCss from '../../../styles/family-form.css' with { loader: 'file' };
import listsCss from '../../../styles/lists.css' with { loader: 'file' };
import { afterLoading } from '../after-loading';
import { I18n } from '../i18n/i18n';
import { familyOnly, officeOnly } from '../people/office';
import { settingsDictionary } from '../settings/settings.i18n';
import { loadStyles } from '../styles';
import { PermissionsApi } from './permissions.api';
import { permissionsDictionary } from './permissions.i18n';

const mayLeave = afterLoading((page: { mayLeave(): Promise<boolean> | boolean } | null) => page?.mayLeave() ?? true);

const parts = {
  permissions: () => inject(I18n).register('permissions', permissionsDictionary),
  permissionStyles: () => loadStyles(formCss),
};

/** What a family allows (slice 9B.20), under /permissions: a guardian for her children, a student for herself, and the office from paper for one child. */
export const permissionsRoutes: Routes = [
  {
    path: '',
    providers: [PermissionsApi],
    resolve: parts,
    children: [
      {
        path: '',
        pathMatch: 'full',
        canMatch: [familyOnly],
        canDeactivate: [mayLeave],
        loadComponent: () => import('./permissions.page').then((m) => m.PermissionsPage),
      },
      {
        path: ':id',
        canMatch: [officeOnly],
        canDeactivate: [mayLeave],
        loadComponent: () => import('./permissions.page').then((m) => m.PermissionsPage),
      },
    ],
  },
];

/** *Was ist erlaubt* among the lists of the school, under /lists/allowed. */
export const allowedRoutes: Routes = [
  {
    path: '',
    pathMatch: 'full',
    providers: [PermissionsApi],
    resolve: {
      permissions: parts.permissions,
      permissionStyles: () => loadStyles(formCss),
      listStyles: () => loadStyles(listsCss),
    },
    loadComponent: () => import('./allowed.page').then((m) => m.AllowedPage),
  },
];

/** What the school asks, under /settings/permissions. */
export const permissionSettingsRoutes: Routes = [
  {
    path: '',
    pathMatch: 'full',
    providers: [PermissionsApi],
    resolve: {
      permissions: parts.permissions,
      permissionStyles: () => loadStyles(formCss),
      settings: () => inject(I18n).register('settings', settingsDictionary),
    },
    canDeactivate: [mayLeave],
    loadComponent: () => import('./permission-settings.page').then((m) => m.PermissionSettingsPage),
  },
];
