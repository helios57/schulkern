import { DOCUMENT, DestroyRef, inject } from '@angular/core';
import { Router } from '@angular/router';
import { AuthService } from '../auth/auth.service';
import { SessionEnd } from '../session-end';

/** How often a person's use of a shared tablet moves the end of her session. */
export const USED_EVERY_MS = 30_000;

/**
 * Whoever signs in personally on a paired tablet has a short session (slice 3A.5; REQ-CUST-GOV-020): it ends after the school's minutes
 * without use. A tap or a key is use, and tells the server. When the session has ended, the page is loaded anew: the tablet shows its own
 * view, and nothing the person saw stays in the browser. While entries wait that she made without a network, the page is not loaded anew: the
 * lists go, and the login page says how many entries wait for her. Returns the way out, or undefined on a person's own device.
 */
export function watchSharedTablet(): (() => void) | undefined {
  const auth = inject(AuthService);
  if (!auth.person()?.idle_minutes) return undefined;
  const document = inject(DOCUMENT);
  const sessionEnd = inject(SessionEnd);
  const router = inject(Router);
  const leave = () => {
    if (sessionEnd.waiting() > 0) {
      void sessionEnd.end('ended');
      void router.navigateByUrl('/login', { state: { ended: true } });
      return;
    }
    void sessionEnd.end();
    document.location.assign('/');
  };
  // Plain timers: an operator of rxjs would sit in the first load of everyone (FRONTEND-AND-UX §1).
  let rest: ReturnType<typeof setTimeout> | undefined;
  let asking = false;
  let over = false;
  const used = () => {
    if (rest !== undefined) return;
    rest = setTimeout(() => (rest = undefined), USED_EVERY_MS);
    if (asking) return;
    asking = true;
    void auth.stillSignedIn().then((signedIn) => {
      asking = false;
      if (!signedIn && !over) leave();
    });
  };
  document.addEventListener('pointerdown', used);
  document.addEventListener('keydown', used);
  inject(DestroyRef).onDestroy(() => {
    over = true;
    clearTimeout(rest);
    document.removeEventListener('pointerdown', used);
    document.removeEventListener('keydown', used);
  });
  return leave;
}
