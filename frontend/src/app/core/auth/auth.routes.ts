import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import authCss from '../../../styles/auth.css' with { loader: 'file' };
import { I18n } from '../i18n/i18n';
import { OFFLINE_READY } from '../offline-mark';
import { loadStyles } from '../styles';
import { authDictionary } from './auth.i18n';
import { LoginConfirmPage } from './login-confirm.page';
import { LoginSentPage } from './login-sent.page';
import { LoginPage } from './login.page';
import { sessionIn } from './session.guard';

// The pages' texts and styles are there before the first of them renders.
const texts = {
  texts: () => inject(I18n).register('auth', authDictionary),
  styles: () => loadStyles(authCss),
};

/**
 * The sign-in pages (boards Login, LoginSent and Totp), loaded only by someone who is not signed
 * in. The code prompt is a chunk of its own: only staff download it.
 */
export const authRoutes: Routes = [
  {
    path: '',
    data: OFFLINE_READY,
    resolve: texts,
    children: [
      { path: '', component: LoginPage, pathMatch: 'full' },
      { path: 'sent', component: LoginSentPage },
      { path: 'confirm', component: LoginConfirmPage },
      // The link of a recovery (slice 5C.2, UJ-11.S3): the same page with its own words.
      { path: 'recovery', component: LoginConfirmPage, data: { recovery: true } },
      // The code prompt of a staff session after the sign-in link (UJ-01.S9, S10, E9).
      {
        path: 'totp',
        canMatch: [sessionIn('MFA_REQUIRED')],
        loadComponent: () => import('./totp.page').then((m) => m.TotpPage),
      },
    ],
  },
];

/** The set-up of the second factor (board Totp, "Einrichten"): the only page of MFA_SETUP_REQUIRED (UJ-01.S3, S8). */
export const secondFactorRoutes: Routes = [
  {
    path: '',
    pathMatch: 'full',
    resolve: texts,
    loadComponent: () => import('./second-factor-setup.page').then((m) => m.SecondFactorSetupPage),
  },
];

/** The demo start page of a demo instance (board Demo, UJ-13.S11); its route exists only there (app.routes.ts). */
export const demoRoutes: Routes = [
  {
    path: '',
    data: OFFLINE_READY,
    pathMatch: 'full',
    resolve: texts,
    loadComponent: () => import('./demo.page').then((m) => m.DemoPage),
  },
];

/** The page of an invitation link (board Invite, UJ-01.S1, S5, E8), for anyone with the link. */
export const inviteRoutes: Routes = [
  {
    path: '',
    pathMatch: 'full',
    resolve: texts,
    loadComponent: () => import('./invite.page').then((m) => m.InvitePage),
  },
];
