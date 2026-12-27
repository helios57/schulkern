import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import lettersCss from '../../../styles/letters.css' with { loader: 'file' };
import listsCss from '../../../styles/lists.css' with { loader: 'file' };
import { afterLoading } from '../after-loading';
import { I18n } from '../i18n/i18n';
import { listsDictionary } from '../lists/lists.i18n';
import { guardianOnly, officeOnly } from '../people/office';
import { settingsDictionary } from '../settings/settings.i18n';
import { loadStyles } from '../styles';
import { CommunesApi } from './communes.api';
import { communesDictionary } from './communes.i18n';
import { LettersApi } from './letters.api';
import { lettersDictionary } from './letters.i18n';

const mayLeave = afterLoading((page: { mayLeave(): Promise<boolean> | boolean } | null) => page?.mayLeave() ?? true);

const texts = {
  letters: () => inject(I18n).register('letters', lettersDictionary),
  lists: () => inject(I18n).register('lists', listsDictionary),
  settings: () => inject(I18n).register('settings', settingsDictionary),
  styles: () => loadStyles(lettersCss, listsCss),
};

const communeTexts = { communes: () => inject(I18n).register('communes', communesDictionary) };

/** The letters of the school (slices 9B.49, 9B.50), under /letters: the trial children, the communes and the confirmations for them, the letters of one child and a new one for the office, and those of a guardian. */
export const lettersRoutes: Routes = [
  {
    path: '',
    providers: [LettersApi],
    resolve: texts,
    children: [
      {
        path: 'mine',
        canMatch: [guardianOnly],
        loadComponent: () => import('./my-letters.page').then((m) => m.MyLettersPage),
      },
      {
        path: 'communes',
        providers: [CommunesApi],
        resolve: communeTexts,
        canMatch: [officeOnly],
        canDeactivate: [mayLeave],
        loadComponent: () => import('./communes.page').then((m) => m.CommunesPage),
      },
      {
        path: 'confirmations',
        providers: [CommunesApi],
        resolve: communeTexts,
        canMatch: [officeOnly],
        loadComponent: () => import('./confirmations.page').then((m) => m.ConfirmationsPage),
      },
      {
        path: 'of/:id',
        canMatch: [officeOnly],
        loadComponent: () => import('./child-letters.page').then((m) => m.ChildLettersPage),
      },
      {
        path: 'of/:id/new',
        canMatch: [officeOnly],
        canDeactivate: [mayLeave],
        loadComponent: () => import('./write.page').then((m) => m.WriteLetterPage),
      },
      {
        path: 'trial/:id',
        canMatch: [officeOnly],
        data: { trial: true },
        loadComponent: () => import('./child-letters.page').then((m) => m.ChildLettersPage),
      },
      {
        path: 'trial/:id/new',
        canMatch: [officeOnly],
        canDeactivate: [mayLeave],
        data: { trial: true },
        loadComponent: () => import('./write.page').then((m) => m.WriteLetterPage),
      },
      {
        path: '',
        pathMatch: 'full',
        canMatch: [officeOnly],
        canDeactivate: [mayLeave],
        loadComponent: () => import('./trial-children.page').then((m) => m.TrialChildrenPage),
      },
    ],
  },
];

/** The templates, who signs and the own signature, under /settings/letters. */
export const letterSettingsRoutes: Routes = [
  {
    path: '',
    pathMatch: 'full',
    providers: [LettersApi],
    resolve: texts,
    canDeactivate: [mayLeave],
    loadComponent: () => import('./settings.page').then((m) => m.LetterSettingsPage),
  },
];
