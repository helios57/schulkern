import { DOCUMENT, DestroyRef, Injectable, inject } from '@angular/core';
import { Router } from '@angular/router';
import { dropAlarm } from './alarm-mark';
import { SessionEnd } from './session-end';

/** The header that says whose page sends a request (httpapi/owner.go). */
const ACCOUNT_HEADER = 'X-Schulkern-Account';
/** Set while a page is loaded anew because somebody else has signed in beside it: the new page says so once. */
const NOTE_KEY = 'schulkern.other-account';
/** Set while the server has not heard yet that somebody signed out here: the account. */
const SIGN_OUT_KEY = 'schulkern.sign-out';

/** How long somebody waits for a server that says nothing, where the page can go on without its answer. */
export const SERVER_WAIT_MS = 3000;

/** What asks with the cookies who is there, or goes on as that person. */
const OF_THE_SESSION = /^\/auth\/(session|refresh|ws-ticket)$/;

/** What was asked for did not come in time. */
export class TooLate extends Error {
  override readonly name = 'TooLate';
}

/** Rejects with TooLate when `sent` has not answered in time. */
export async function inTime<T>(sent: Promise<T>, limitMs: number): Promise<T> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  const late = new Promise<never>((_, reject) => {
    timer = setTimeout(() => reject(new TooLate()), limitMs);
  });
  try {
    return await Promise.race([sent, late]);
  } finally {
    clearTimeout(timer);
  }
}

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
  /** See signOut(); set only where the browser stored nothing. */
  private due: string | null = null;
  private leavingNow: Promise<Response> | undefined;

  constructor() {
    const back = () => {
      if (this.signOutDue) this.finishSignOut().catch(() => undefined);
    };
    // She signs out in another tab: this one is over at once too, also without a network. What waits here stays for her.
    const elsewhere = (event: StorageEvent) => {
      if (event.key === SIGN_OUT_KEY && event.newValue !== null && event.newValue === this.owner)
        void this.sessionEnd.end('ended');
    };
    const view = this.document.defaultView;
    view?.addEventListener('online', back);
    view?.addEventListener('storage', elsewhere);
    inject(DestroyRef).onDestroy(() => {
      view?.removeEventListener('online', back);
      view?.removeEventListener('storage', elsewhere);
    });
  }

  /** Somebody signed out here, and the server has not heard it yet. */
  get signOutDue(): boolean {
    return this.dueSignOut() !== null;
  }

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
    dropAlarm(account);
    if (account === this.owner) this.name = name || this.name;
    // Somebody has signed in: her sign-in has ended the session that was to end.
    if (this.signOutDue) this.forgetSignOut();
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
   * long the caller waits for the server to begin its answer. The request itself goes on: a renewed cookie is not lost with an answer that comes
   * late, and a late "another person" still ends the page.
   */
  async fetch(path: string, init: RequestInit = {}, limitMs?: number): Promise<Response> {
    const headers = new Headers(init.headers);
    if (this.owner) headers.set(ACCOUNT_HEADER, this.owner);
    const send = () => fetch(path, { credentials: 'same-origin', cache: 'no-store', ...init, headers });
    const sent = this.signOutDue ? this.beforeAnything(path).then(send) : send();
    const answer = sent.then((response) => this.checked(response));
    if (limitMs !== undefined) {
      answer.catch(() => undefined);
      await inTime(sent, limitMs);
    }
    return answer;
  }

  private async checked(response: Response): Promise<Response> {
    if (response.status === 409) {
      const { error } = (await response
        .clone()
        .json()
        .catch(() => ({}))) as { error?: string };
      if (error === 'other_account') await this.leave();
    }
    return response;
  }

  /**
   * Signs the browser out. When the server does not hear it, the sign-out stays due, for every tab and also after the page was closed: it is sent
   * before anything else, as soon as the server can be asked again. So nobody is signed in again with the cookies that are still there.
   */
  async signOut(): Promise<Response> {
    dropAlarm();
    try {
      this.document.defaultView!.localStorage.setItem(SIGN_OUT_KEY, this.owner);
    } catch {
      this.due = this.owner;
    }
    return this.finishSignOut();
  }

  /** The account whose sign-out the server has not heard; null for none. What another tab has sent is no longer due here either. */
  private dueSignOut(): string | null {
    try {
      return this.document.defaultView!.localStorage.getItem(SIGN_OUT_KEY) ?? this.due;
    } catch {
      return this.due;
    }
  }

  /**
   * Sends the sign-out that is due before a request. What only the cookies of whoever left can answer waits for it; everything else goes on when the
   * server does not take it in time: a new sign-in ends the former session itself.
   */
  private async beforeAnything(path: string): Promise<void> {
    try {
      await this.finishSignOut();
    } catch (error) {
      if (OF_THE_SESSION.test(path)) throw error;
    }
  }

  private forgetSignOut(): void {
    this.due = null;
    try {
      this.document.defaultView!.localStorage.removeItem(SIGN_OUT_KEY);
    } catch {
      // Nothing was stored.
    }
  }

  /** One at a time: the answer of a second one could take away the cookies of whoever has signed in after the first. */
  private finishSignOut(): Promise<Response> {
    this.leavingNow ??= this.sendSignOut().finally(() => (this.leavingNow = undefined));
    return this.leavingNow;
  }

  private async sendSignOut(): Promise<Response> {
    const account = this.dueSignOut();
    const limit = new AbortController();
    const timer = setTimeout(() => limit.abort(), SERVER_WAIT_MS);
    const response = await fetch('/auth/logout', {
      method: 'POST',
      credentials: 'same-origin',
      cache: 'no-store',
      keepalive: true,
      headers: account ? { [ACCOUNT_HEADER]: account } : {},
      signal: limit.signal,
    }).finally(() => clearTimeout(timer));
    // A refusal is an answer: with another person's cookies (409) her session has ended already.
    if (response.status >= 500) throw new Error(`the sign-out was answered ${response.status}`);
    this.forgetSignOut();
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
