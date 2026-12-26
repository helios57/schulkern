import { inject } from '@angular/core';
import { Routes } from '@angular/router';
import { AuthService } from './core/auth/auth.service';
import { sessionIn } from './core/auth/session.guard';
import { OFFLINE_READY } from './core/offline-mark';
import { I18n } from './core/i18n/i18n';
import { School } from './core/school';
import { loadStart } from './core/start-files';

/** The frame of the pages before the sign-in: whoever is signed in never needs it. */
const bare = () => import('./core/shell/bare').then((m) => m.Bare);

// Each area is a lazy route tree (FRONTEND-AND-UX §1): the sign-in pages and the set-up of the
// second factor in the bare shell, and the signed-in shell with the RPC client, which someone who
// is not signed in never downloads. A staff session without its second factor matches only the
// set-up (/account/second-factor) or the code prompt (/login/totp) (UJ-01.S3).
export const routes: Routes = [
  {
    path: 'login',
    data: OFFLINE_READY,
    loadComponent: bare,
    loadChildren: () => import('./core/auth/auth.routes').then((m) => m.authRoutes),
  },
  // An invitation link (UJ-01.S1): whoever opens it, signed in or not.
  {
    path: 'invite',
    loadComponent: bare,
    loadChildren: () => import('./core/auth/auth.routes').then((m) => m.inviteRoutes),
  },
  // A shared tablet shows its pairing code (slice 3A.5, UJ-11.S6): open to everyone.
  {
    path: 'device',
    loadComponent: bare,
    loadChildren: () => import('./core/devices/device.routes').then((m) => m.devicePairingRoutes),
  },
  // The demo start page exists only on a demo instance (SCHULKERN_DEMO=1, UJ-13.S11); elsewhere /demo
  // matches nothing and ends on the login page (UJ-13.E7).
  {
    path: 'demo',
    data: OFFLINE_READY,
    loadComponent: bare,
    canMatch: [() => inject(School).testing()?.demo === true],
    loadChildren: () => import('./core/auth/auth.routes').then((m) => m.demoRoutes),
  },
  // Without a network and a session: the list of the running alarm that this device keeps, or a word that nothing else opens (slice 7B.9, UJ-09.S90).
  {
    path: 'standby',
    loadComponent: bare,
    loadChildren: () => import('./features/safety/standby.routes').then((m) => m.standbyRoutes),
  },
  {
    path: 'account/second-factor',
    loadComponent: bare,
    canMatch: [sessionIn('MFA_SETUP_REQUIRED')],
    loadChildren: () => import('./core/auth/auth.routes').then((m) => m.secondFactorRoutes),
  },
  {
    path: '',
    canMatch: [sessionIn('FULL')],
    // A paired tablet has its one view instead of the shell. The two never share a page load: a tablet pairs, and a person signs in
    // there, with a new one.
    loadChildren: () => {
      if (inject(AuthService).person()?.device)
        return import('./core/devices/device.routes').then((m) => m.deviceRoutes);
      loadStart('shell', inject(I18n).locale());
      return import('./core/shell/shell.routes').then((m) => m.shellRoutes);
    },
  },
  { path: '**', redirectTo: '' },
];
