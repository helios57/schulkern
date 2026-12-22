import { inject } from '@angular/core';
import { CanMatchFn, Router } from '@angular/router';
import { School } from '../school';
import { AuthService, SessionState, homeOf } from './auth.service';

/**
 * A match guard for a session in one state: someone who is not signed in goes to the login page,
 * a session in another state to its own page (homeOf). A match guard, so that someone who is not
 * signed in does not even download the signed-in shell and its RPC client, and a staff session
 * without its second factor reaches only the set-up or the code prompt (UJ-01.S3). On a demo instance
 * someone who is not signed in goes to the demo start page instead (UJ-13.S11).
 */
export const sessionIn =
  (state: SessionState): CanMatchFn =>
  async () => {
    const router = inject(Router);
    const school = inject(School);
    const auth = inject(AuthService);
    const person = await auth.session();
    // A shared tablet whose pairing has ended shows a new code (UJ-11.S6, E27).
    if (!person && auth.deviceEnded()) return router.parseUrl('/device?ended=1');
    if (!person) return router.createUrlTree([school.testing()?.demo ? '/demo' : '/login']);
    return (person.state ?? 'FULL') === state ? true : router.parseUrl(homeOf(person));
  };
