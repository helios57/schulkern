import { DOCUMENT, Injectable, inject } from '@angular/core';
import { Router } from '@angular/router';
import { SessionEnd } from './session-end';

/**
 * Whose page this is. A page belongs to the account it was opened for, from the moment it connects: what it shows, holds and asks for is
 * hers. The cookies of the browser can change to another person's at any time, in another tab or while this one was asleep. So every answer
 * that names the person is checked here: the ticket of each connection, WhoAmI and the answers of /auth.
 */
@Injectable({ providedIn: 'root' })
export class PageOwner {
  private readonly sessionEnd = inject(SessionEnd);
  private readonly router = inject(Router);
  private readonly document = inject(DOCUMENT);
  private owner = '';

  /** The page opens for this account; the first one stays its owner. */
  claim(account: string): void {
    this.owner ||= account;
  }

  /**
   * Goes on when the account is the owner's (or the page has none yet). For another one the page is loaded anew where it was going, and the
   * caller never goes on: nothing of the one person reaches the other.
   */
  async mine(account: string | undefined): Promise<void> {
    if (!account || this.owner === '' || account === this.owner) return;
    this.sessionEnd.end();
    const to = this.router.currentNavigation();
    this.document.location.assign(to ? this.router.serializeUrl(to.finalUrl ?? to.extractedUrl) : '/');
    await new Promise<never>(() => undefined);
  }
}
