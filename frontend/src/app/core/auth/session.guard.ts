import { inject } from '@angular/core';
import { CanMatchFn, Router } from '@angular/router';
import { PushNotice } from '../account/push-notice';
import { School } from '../school';
import { keepStart } from '../start-files';
import { AuthService, NoAnswer, SESSION_WAIT_MS, SessionState, homeOf } from './auth.service';

/**
 * A match guard for a session in one state: someone who is not signed in goes to the login page,
 * a session in another state to its own page (homeOf). A match guard, so that someone who is not
 * signed in does not even download the signed-in shell and its RPC client, and a staff session
 * without its second factor reaches only the set-up or the code prompt (UJ-01.S3). On a demo instance
 * someone who is not signed in goes to the demo start page instead (UJ-13.S11).
 *
 * When nobody answers, the person of this page moves on between its pages (issue 399, UJ-06.E65). Nothing goes out in her name before the server knows
 * her again: every connection takes a new ticket, and every request says whose page sends it (PageOwner); a session that ended leads to the
 * login page, another person's to a new page. Everything else without an answer fails, and the page she is on stays (NavigationNote).
 */
export const sessionIn =
  (state: SessionState): CanMatchFn =>
  async (_, segments) => {
    const router = inject(Router);
    const push = inject(PushNotice);
    const school = inject(School);
    const auth = inject(AuthService);
    let person;
    try {
      person = await auth.session(auth.movesOn(state) ? SESSION_WAIT_MS : undefined);
    } catch (error) {
      if (error instanceof NoAnswer && auth.movesOn(state)) return true;
      // The app opened from this device without a network (public/push-worker.js): the running alarm is the one thing it shows then (UJ-09.S90).
      if (error instanceof NoAnswer && !auth.person() && navigator.serviceWorker?.controller)
        return router.parseUrl('/standby');
      throw error;
    }
    // A session that ended while no page was open, and a paired tablet: no start page to load ahead.
    if (!person || person.device) keepStart(null);
    // A shared tablet whose pairing has ended shows a new code (UJ-11.S6, E27).
    if (!person && auth.deviceEnded()) return router.parseUrl('/device?ended=1');
    // A tapped push leads to its notice after the sign-in.
    if (!person) push.keep(segments.map((s) => s.path).join('/'));
    if (!person) return router.createUrlTree([school.testing()?.demo ? '/demo' : '/login']);
    return (person.state ?? 'FULL') === state ? true : router.parseUrl(homeOf(person));
  };
