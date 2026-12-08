import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import { I18n } from '../i18n/i18n';
import { accountDictionary } from './account.i18n';

/** The own account: the account page with the sign-in methods (slice 1C.1; devices follow in 1C.3) and Darstellung (1C.2). */
export const accountRoutes: Routes = [
  {
    path: '',
    pathMatch: 'full',
    resolve: { texts: () => inject(I18n).register('account', accountDictionary) },
    loadComponent: () => import('./account.page').then((m) => m.AccountPage),
  },
  {
    path: 'appearance',
    resolve: { texts: () => inject(I18n).register('account', accountDictionary) },
    loadComponent: () => import('./appearance.page').then((m) => m.AppearancePage),
  },
];
