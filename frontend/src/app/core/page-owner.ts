import { DOCUMENT, Injectable, inject } from '@angular/core';
import { Router } from '@angular/router';
import { SessionEnd } from './session-end';

/** The header that says whose page sends a request (httpapi/owner.go). */
const ACCOUNT_HEADER = 'X-Schulkern-Account';
/** Set while a page is loaded anew because somebody else has signed in beside it: the new page says so once. */
const NOTE_KEY = 'schulkern.other-account';

/** How the account of a paired tablet begins. */
const TABLET = 'device:';

/** Somebody signed in on a page where entries of another person wait, and left them there: she is signed out again. */
export class KeptForOwner extends Error {
  override readonly name = 'KeptForOwner';
}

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
  /** How she is called, for a question to somebody else. */
  private name = '';

  /** Whose page it is: the id of her account, or of the paired tablet; '' before anybody is named. */
  get account(): string {
    return this.owner;
  }

  /** How the owner is called; '' when nobody has said it. */
  get called(): string {
    return this.name;
  }

  /** The page opens for this account; the first one stays its owner. A paired tablet has one of its own ("device:<id>"). */
  claim(account: string | undefined, name = ''): void {
    if (!account) return;
    this.owner ||= account;
    if (account === this.owner) this.name = name || this.name;
    this.sessionEnd.began();
  }

  /**
   * Goes on when the account is the owner's (or the page has none yet). For another one the page is loaded anew, at `to` or where it was
   * going, and the caller never goes on: nothing of the one person reaches the other. While entries of the owner wait that nobody else has
   * (core/offline-vault), the other person is asked first; when she keeps them, the page goes to the login page, and a sign-in that she made here
   * (`to` is given) is taken back and throws KeptForOwner.
   */
  async mine(account: string | undefined, to?: string): Promise<void> {
    if (account && this.owner !== '' && account !== this.owner) await this.leave(to, account);
  }

  /**
   * The one way to ask the server over HTTP. An answer that the cookies are another person's by now ends the page like mine(). `limitMs` is how
   * long it waits for the server to begin its answer; once it has begun, nothing is cut off: the silence after "another person" is no missing answer.
   */
  async fetch(path: string, init: RequestInit = {}, limitMs?: number): Promise<Response> {
    const headers = new Headers(init.headers);
    if (this.owner) headers.set(ACCOUNT_HEADER, this.owner);
    const limit = new AbortController();
    const timer = limitMs === undefined ? undefined : setTimeout(() => limit.abort(), limitMs);
    const signal = limitMs === undefined ? init.signal : limit.signal;
    const response = await fetch(path, {
      credentials: 'same-origin',
      cache: 'no-store',
      ...init,
      signal,
      headers,
    }).finally(() => clearTimeout(timer));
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

  private async leave(to?: string, account = ''): Promise<never> {
    if (this.sessionEnd.waiting() > 0) {
      // The short session of a person on a shared tablet is over and the browser is the tablet again: nobody is there to be asked.
      if (account.startsWith(TABLET) && !this.owner.startsWith(TABLET)) return this.keep();
      if (!(await this.sessionEnd.mayLose(this.name))) {
        if (to === undefined) return this.keep();
        await fetch('/auth/logout', { method: 'POST', credentials: 'same-origin', cache: 'no-store' }).catch(
          () => undefined,
        );
        throw new KeptForOwner();
      }
    }
    // After she signed out nothing of hers was going on any more: who comes next needs no word about it.
    if (!this.sessionEnd.ended) {
      try {
        sessionStorage.setItem(NOTE_KEY, '1');
      } catch {
        // Without storage the new page just opens.
      }
    }
    await this.sessionEnd.end();
    const location = this.document.location;
    const going = this.router.currentNavigation();
    const target = to ?? (going ? this.router.serializeUrl(going.finalUrl ?? going.extractedUrl) : '/');
    // The browser loads nothing for an address that differs in the fragment alone.
    if (target.split('#')[0] === location.pathname + location.search) location.reload();
    else location.assign(target);
    return new Promise<never>(() => undefined);
  }

  /** The lists are gone, what waits stays: the login page says so, and she signs in there again. */
  private async keep(): Promise<never> {
    await this.sessionEnd.end('ended');
    await this.router.navigateByUrl('/login', { state: { ended: true } });
    return new Promise<never>(() => undefined);
  }
}
