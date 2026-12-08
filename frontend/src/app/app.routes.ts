import { inject } from '@angular/core';
import { CanActivateFn, Router, Routes } from '@angular/router';
import { AuthService } from './core/auth/auth.service';
import { StartPage } from './core/shell/start.page';

/** Only for someone who is signed in; everyone else goes to the login page. */
const signedIn: CanActivateFn = async () => {
  const router = inject(Router);
  return (await inject(AuthService).session()) ? true : router.createUrlTree(['/login']);
};

// Each area is a lazy route tree (FRONTEND-AND-UX §1). The start page is what a signed-in person
// sees until the signed-in shell arrives (slice K3).
export const routes: Routes = [
  { path: '', component: StartPage, pathMatch: 'full', canActivate: [signedIn] },
  { path: 'login', loadChildren: () => import('./core/auth/auth.routes').then((m) => m.authRoutes) },
  { path: '**', redirectTo: '' },
];
