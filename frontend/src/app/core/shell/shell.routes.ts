import { inject } from '@angular/core';
import { Router, Routes } from '@angular/router';
import { provideRpc } from '../rpc/rpc';
import { SessionStore } from '../rpc/session.store';
import { Shell } from './shell';
import { StartPage } from './start.page';

/**
 * The signed-in area (slice K3), loaded only after the session check (app.routes.ts). It brings
 * the RPC client: one socket per browser, a ticket per connection. The shell renders once WhoAmI
 * has answered over the socket; without an answer the login page opens.
 */
export const shellRoutes: Routes = [
  {
    path: '',
    component: Shell,
    providers: [provideRpc(), SessionStore],
    resolve: {
      me: async () => (await inject(SessionStore).start()) || inject(Router).createUrlTree(['/login']),
    },
    children: [{ path: '', component: StartPage, pathMatch: 'full' }],
  },
];
