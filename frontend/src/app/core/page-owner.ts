import { DOCUMENT, Injectable, inject } from '@angular/core';
import { Router } from '@angular/router';
import { SessionEnd } from './session-end';

/** The header that says whose page sends a request (httpapi/owner.go). */
const ACCOUNT_HEADER = 'X-Schulkern-Account';
/** Set while a page is loaded anew because somebody else has signed in beside it: the new page says so once. */
const NOTE_KEY = 'schulkern.other-account';

/**
 * Whose page this is. A page belongs to the account it was opened for, from the first answer that names it: what it shows, holds and asks
 * for is hers. The cookies of the browser can change to another person's at any time, in another tab or while this one was asleep. So every
 * answer that names the person is checked here (the ticket of each connection, WhoAmI, the answers of /auth), and every request says whose
 * page sends it: the server refuses one that does not fit the cookies before anything runs.
 */
@Injectable({ providedIn: 'root' })
export class PageOwner {
  private readonly sessionEnd = inject(SessionEnd);
  private readonly router = inject(Router);
  private readonly document = inject(DOCUMENT);
  private owner = '';

  /** The page opens for this account; the first one stays its owner. */
  claim(account: string | undefined): void {
    if (!account) return;
    this.owner ||= account;
    this.sessionEnd.began();
  }

  /**
   * Goes on when the account is the owner's (or the page has none yet). For another one the page is loaded anew, at `to` or where it was
   * going, and the caller never goes on: nothing of the one person reaches the other.
   */
  async mine(account: string | undefined, to?: string): Promise<void> {
    if (account && this.owner !== '' && account !== this.owner) await this.leave(to);
  }

  /** The one way to ask the server over HTTP. An answer that the cookies are another person's by now ends the page like mine(). */
  async fetch(path: string, init: RequestInit = {}): Promise<Response> {
    const headers = new Headers(init.headers);
    if (this.owner) headers.set(ACCOUNT_HEADER, this.owner);
    const response = await fetch(path, { credentials: 'same-origin', cache: 'no-store', ...init, headers });
    if (response.status === 409) {
      const { error } = (await response
        .clone()
        .json()
        .catch(() => ({}))) as { error?: string };
      if (error === 'other_account') await this.leave();
    }
    return response;
  }

  /** Whether this page was loaded because somebody else had signed in beside the one before; asked once. */
  takeNote(): boolean {
    try {
      const note = sessionStorage.getItem(NOTE_KEY) !== null;
      sessionStorage.removeItem(NOTE_KEY);
      return note;
    } catch {
      return false;
    }
  }

  private async leave(to?: string): Promise<never> {
    // After she signed out nothing of hers was going on any more: who comes next needs no word about it.
    if (!this.sessionEnd.ended) {
      try {
        sessionStorage.setItem(NOTE_KEY, '1');
      } catch {
        // Without storage the new page just opens.
      }
    }
    this.sessionEnd.end();
    const location = this.document.location;
    const going = this.router.currentNavigation();
    const target = to ?? (going ? this.router.serializeUrl(going.finalUrl ?? going.extractedUrl) : '/');
    // The browser loads nothing for an address that differs in the fragment alone.
    if (target.split('#')[0] === location.pathname + location.search) location.reload();
    else location.assign(target);
    return new Promise<never>(() => undefined);
  }
}
