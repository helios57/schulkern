import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import documentsCss from '../../../styles/documents.css' with { loader: 'file' };
import listsCss from '../../../styles/lists.css' with { loader: 'file' };
import { afterLoading } from '../after-loading';
import { I18n } from '../i18n/i18n';
import { listsDictionary } from '../lists/lists.i18n';
import { documentOwners, listReaders, officeOnly } from '../people/office';
import { settingsDictionary } from '../settings/settings.i18n';
import { loadStyles } from '../styles';
import { DocumentsApi } from './documents.api';
import { documentsDictionary } from './documents.i18n';

const mayLeave = afterLoading((page: { mayLeave(): Promise<boolean> | boolean } | null) => page?.mayLeave() ?? true);

const texts = {
  documents: () => inject(I18n).register('documents', documentsDictionary),
  styles: () => loadStyles(documentsCss),
};

/** The documents of the school (slices 9B.47, 9B.48), under /papers: one's own and those of the children, one person for the staff, and what is missing. */
export const documentsRoutes: Routes = [
  {
    path: '',
    providers: [DocumentsApi],
    resolve: texts,
    children: [
      {
        path: 'list',
        canMatch: [officeOnly],
        resolve: {
          lists: () => inject(I18n).register('lists', listsDictionary),
          listStyles: () => loadStyles(listsCss),
        },
        loadComponent: () => import('./document-list.page').then((m) => m.DocumentListPage),
      },
      {
        path: 'team',
        canMatch: [officeOnly],
        data: { team: true },
        resolve: {
          lists: () => inject(I18n).register('lists', listsDictionary),
          listStyles: () => loadStyles(listsCss),
        },
        loadComponent: () => import('./document-list.page').then((m) => m.DocumentListPage),
      },
      {
        path: 'of-team/:id',
        canMatch: [officeOnly],
        canDeactivate: [mayLeave],
        data: { team: true },
        loadComponent: () => import('./child-documents.page').then((m) => m.ChildDocumentsPage),
      },
      {
        path: 'of/:id',
        canMatch: [listReaders],
        canDeactivate: [mayLeave],
        loadComponent: () => import('./child-documents.page').then((m) => m.ChildDocumentsPage),
      },
      {
        path: '',
        pathMatch: 'full',
        canMatch: [documentOwners],
        canDeactivate: [mayLeave],
        loadComponent: () => import('./my-documents.page').then((m) => m.MyDocumentsPage),
      },
    ],
  },
];

/** Which documents the school keeps, under /settings/documents. */
export const documentSettingsRoutes: Routes = [
  {
    path: '',
    pathMatch: 'full',
    providers: [DocumentsApi],
    resolve: {
      documents: () => inject(I18n).register('documents', documentsDictionary),
      settings: () => inject(I18n).register('settings', settingsDictionary),
      lists: () => inject(I18n).register('lists', listsDictionary),
      styles: () => loadStyles(documentsCss),
    },
    canDeactivate: [mayLeave],
    loadComponent: () => import('./document-settings.page').then((m) => m.DocumentSettingsPage),
  },
];
