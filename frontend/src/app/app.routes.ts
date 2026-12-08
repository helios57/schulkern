import { Routes } from '@angular/router';
import { sessionIn } from './core/auth/session.guard';
import { Bare } from './core/shell/bare';

// Each area is a lazy route tree (FRONTEND-AND-UX §1): the sign-in pages and the set-up of the
// second factor in the bare shell, and the signed-in shell with the RPC client, which someone who
// is not signed in never downloads. A staff session without its second factor matches only the
// set-up (/account/second-factor) or the code prompt (/login/totp) (UJ-01.S3).
export const routes: Routes = [
  {
    path: 'login',
    component: Bare,
    loadChildren: () => import('./core/auth/auth.routes').then((m) => m.authRoutes),
  },
  {
    path: 'account/second-factor',
    component: Bare,
    canMatch: [sessionIn('MFA_SETUP_REQUIRED')],
    loadChildren: () => import('./core/auth/auth.routes').then((m) => m.secondFactorRoutes),
  },
  {
    path: '',
    canMatch: [sessionIn('FULL')],
    loadChildren: () => import('./core/shell/shell.routes').then((m) => m.shellRoutes),
  },
  { path: '**', redirectTo: '' },
];
