import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import { I18n } from '../i18n/i18n';
import { accountDictionary } from './account.i18n';

/** The own account (slice 1C.2: appearance and language; the account page follows in 1C.3). */
export const accountRoutes: Routes = [
  {
    path: 'appearance',
    resolve: { texts: () => inject(I18n).register('account', accountDictionary) },
    loadComponent: () => import('./appearance.page').then((m) => m.AppearancePage),
  },
];
