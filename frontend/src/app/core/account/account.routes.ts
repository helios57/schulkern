import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import accountCss from '../../../styles/account.css' with { loader: 'file' };
import authCss from '../../../styles/auth.css' with { loader: 'file' };
import calendarsCss from '../../../styles/calendars-and-colours.css' with { loader: 'file' };
import { authDictionary } from '../auth/auth.i18n';
import { I18n } from '../i18n/i18n';
import { loadStyles } from '../styles';
import { Unsaved } from '../unsaved';
import { accountDictionary } from './account.i18n';

const texts = {
  texts: () => inject(I18n).register('account', accountDictionary),
  styles: () => loadStyles(accountCss, calendarsCss),
};

/**
 * The own account: the account page with the sign-in methods and the devices (slice 1C.3, board
 * Account), the appearance and language (slice 1C.2), and the optional second factor of a guardian
 * or student (board Totp, "Einrichten"; UJ-11.S12), which returns to the account page.
 */
export const accountRoutes: Routes = [
  {
    path: '',
    pathMatch: 'full',
    resolve: texts,
    // A picture of her signature that is chosen and not saved.
    canDeactivate: [() => inject(Unsaved).mayLeave()],
    loadComponent: () => import('./account.page').then((m) => m.AccountPage),
  },
  {
    path: 'appearance',
    resolve: texts,
    loadComponent: () => import('./appearance.page').then((m) => m.AppearancePage),
  },
  {
    // Konto › API-Zugang (slice 1D.20, board ApiAccess): the own personal API keys.
    path: 'api',
    resolve: texts,
    loadComponent: () => import('./api-access.page').then((m) => m.ApiAccessPage),
  },
  {
    path: 'factor',
    resolve: { texts: () => inject(I18n).register('auth', authDictionary), styles: () => loadStyles(authCss) },
    data: { done: '/account' },
    loadComponent: () => import('../auth/second-factor-setup.page').then((m) => m.SecondFactorSetupPage),
  },
];
