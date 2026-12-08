import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import { I18n } from '../i18n/i18n';
import { authDictionary } from './auth.i18n';
import { LoginConfirmPage } from './login-confirm.page';
import { LoginSentPage } from './login-sent.page';
import { LoginPage } from './login.page';
import { sessionIn } from './session.guard';

// The pages' texts are there before the first of them renders.
const texts = { texts: () => inject(I18n).register('auth', authDictionary) };

/**
 * The sign-in pages (boards Login, LoginSent and Totp), loaded only by someone who is not signed
 * in. The code prompt is a chunk of its own: only staff download it.
 */
export const authRoutes: Routes = [
  {
    path: '',
    resolve: texts,
    children: [
      { path: '', component: LoginPage, pathMatch: 'full' },
      { path: 'sent', component: LoginSentPage },
      { path: 'confirm', component: LoginConfirmPage },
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
