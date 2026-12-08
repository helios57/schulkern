import { inject } from '@angular/core';
import { CanMatchFn, Router, Routes } from '@angular/router';
import { AuthService } from './core/auth/auth.service';
import { Bare } from './core/shell/bare';

/**
 * Only for someone who is signed in; everyone else goes to the login page. A match guard, so that
 * someone who is not signed in does not even download the signed-in shell and its RPC client.
 */
const signedIn: CanMatchFn = async () => {
  const router = inject(Router);
  return (await inject(AuthService).session()) ? true : router.createUrlTree(['/login']);
};

// Each area is a lazy route tree (FRONTEND-AND-UX §1): the sign-in pages in the bare shell, and the
// signed-in shell with the RPC client, which someone who is not signed in never downloads.
export const routes: Routes = [
  {
    path: 'login',
    component: Bare,
    loadChildren: () => import('./core/auth/auth.routes').then((m) => m.authRoutes),
  },
  {
    path: '',
    canMatch: [signedIn],
    loadChildren: () => import('./core/shell/shell.routes').then((m) => m.shellRoutes),
  },
  { path: '**', redirectTo: '' },
];
