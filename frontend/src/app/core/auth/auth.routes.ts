import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import { I18n } from '../i18n/i18n';
import { authDictionary } from './auth.i18n';
import { LoginConfirmPage } from './login-confirm.page';
import { LoginSentPage } from './login-sent.page';
import { LoginPage } from './login.page';

/** The sign-in pages (boards Login and LoginSent), loaded only by someone who is not signed in. */
export const authRoutes: Routes = [
  {
    path: '',
    // The pages' texts are there before the first of them renders.
    resolve: { texts: () => inject(I18n).register('auth', authDictionary) },
    children: [
      { path: '', component: LoginPage, pathMatch: 'full' },
      { path: 'sent', component: LoginSentPage },
      { path: 'confirm', component: LoginConfirmPage },
    ],
  },
];
