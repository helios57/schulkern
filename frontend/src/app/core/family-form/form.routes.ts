import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import formCss from '../../../styles/family-form.css' with { loader: 'file' };
import listsCss from '../../../styles/lists.css' with { loader: 'file' };
import { afterLoading } from '../after-loading';
import { I18n } from '../i18n/i18n';
import { listsDictionary } from '../lists/lists.i18n';
import { guardianOnly, officeOnly } from '../people/office';
import { settingsDictionary } from '../settings/settings.i18n';
import { loadStyles } from '../styles';
import { FormApi } from './form.api';
import { formDictionary } from './form.i18n';

const mayLeave = afterLoading((page: { mayLeave(): Promise<boolean> | boolean } | null) => page?.mayLeave() ?? true);

const texts = {
  form: () => inject(I18n).register('form', formDictionary),
  styles: () => loadStyles(formCss),
};

/** The form of the families (slice 9B.18), under /family-form: a guardian's children and their forms, and the changes that the office checks. */
export const formRoutes: Routes = [
  {
    path: '',
    providers: [FormApi],
    resolve: texts,
    children: [
      {
        path: 'changes',
        canMatch: [officeOnly],
        // The tabs of *Personen*.
        resolve: { lists: () => inject(I18n).register('lists', listsDictionary) },
        children: [
          {
            path: '',
            pathMatch: 'full',
            loadComponent: () => import('./change-list.page').then((m) => m.FormChangeListPage),
          },
          {
            path: ':id',
            canDeactivate: [mayLeave],
            loadComponent: () => import('./changes.page').then((m) => m.FormChangesPage),
          },
        ],
      },
      {
        path: 'check',
        canMatch: [officeOnly],
        // The filter by site and level.
        resolve: { lists: () => inject(I18n).register('lists', listsDictionary) },
        children: [
          {
            path: '',
            pathMatch: 'full',
            canDeactivate: [mayLeave],
            resolve: { listStyles: () => loadStyles(listsCss) },
            loadComponent: () => import('./check.page').then((m) => m.FormCheckPage),
          },
          {
            path: ':id/:guardian',
            canDeactivate: [mayLeave],
            loadComponent: () => import('./form.page').then((m) => m.FamilyFormPage),
          },
        ],
      },
      {
        path: '',
        pathMatch: 'full',
        canMatch: [guardianOnly],
        loadComponent: () => import('./forms.page').then((m) => m.FamilyFormsPage),
      },
      {
        path: ':id',
        canMatch: [guardianOnly],
        canDeactivate: [mayLeave],
        loadComponent: () => import('./form.page').then((m) => m.FamilyFormPage),
      },
    ],
  },
];

/** How the school puts the form together, under /settings/family-form. */
export const formSettingsRoutes: Routes = [
  {
    path: '',
    pathMatch: 'full',
    providers: [FormApi],
    resolve: {
      form: texts.form,
      styles: () => loadStyles(formCss),
      settings: () => inject(I18n).register('settings', settingsDictionary),
    },
    canDeactivate: [mayLeave],
    loadComponent: () => import('./form-settings.page').then((m) => m.FormSettingsPage),
  },
];
