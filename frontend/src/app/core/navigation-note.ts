import { DOCUMENT, ErrorHandler, Injectable, inject, signal, untracked } from '@angular/core';
import { NavigationBehaviorOptions, NavigationError, NavigationStart, Router } from '@angular/router';
import { AuthError, NoAnswer, SESSION_WAIT_MS } from './auth/auth.service';
import { PageOwner, TooLate } from './page-owner';
import { SessionEnd } from './session-end';
import { Unsaved } from './unsaved';

/** What a browser says of a part of the app that it could not load: Chromium, Firefox, Safari, and loadStyles. */
const NOT_LOADED = /dynamically imported module|Importing a module script failed|^The stylesheet .* did not load$/i;

/** The `info` of a navigation that follows from an action that ended: what is said of the part it waited for goes along (partFailed). */
export const KEEPS_PART = 'keepsPart';

/** A page that did not open: it needs a connection, it failed, or it belongs to a new version of the app. */
export interface NotOpenedPage {
  readonly why: 'offline' | 'failed' | 'version';
  /** Its address. */
  readonly to: string;
  /** Not the page: a part of the open one, which an action waited for. The action has ended, and she can try it again. */
  readonly part?: true;
}

/**
 * The pages that did not open (issue 399). The one she is on stays, and the frame around it says why (NotOpened): it is not on this device and there is no
 * network, the server is away, or its files are gone because a new version of the app is out, which is loaded then. Any other error of a
 * navigation is a defect and is reported as one.
 */
@Injectable({ providedIn: 'root' })
export class NavigationNote {
  private readonly document = inject(DOCUMENT);
  private readonly errors = inject(ErrorHandler);
  private readonly router = inject(Router);
  private readonly owner = inject(PageOwner);
  private readonly unsaved = inject(Unsaved);
  private readonly sessionEnd = inject(SessionEnd);
  readonly note = signal<NotOpenedPage | null>(null);

  constructor() {
    // It lives as long as the router does.
    this.router.events.subscribe((event) => {
      if (!(event instanceof NavigationStart)) return;
      if (this.note()?.part && this.router.currentNavigation()?.extras.info === KEEPS_PART) return;
      this.note.set(null);
    });
  }

  /**
   * Opens a page without a link. False when it did not open: the router does not throw then, and the caller must not go on as if it had
   * (ESLint asks for this way where somebody signs in or out).
   */
  async goTo(url: string, extras?: NavigationBehaviorOptions): Promise<boolean> {
    return (await this.router.navigateByUrl(url, extras)) !== false || this.note() === null;
  }

  /** *Nochmals öffnen*: with a full load, once nothing typed is lost with it. */
  async again(page: NotOpenedPage): Promise<void> {
    if (page.why === 'offline' && this.offline()) await this.goTo(page.to);
    else if (await this.mayLoad()) this.document.location.assign(page.to);
  }

  failed(event: NavigationError): void {
    // After the end of a session no page of hers opens any more: every other address leads to the sign-in.
    const to = this.sessionEnd.ended && !/^\/(login|demo|device)\b/.test(event.url) ? '/' : event.url;
    this.tell(event.error, { to });
  }

  /** A part of the open page did not come, and the action that waited for it has ended (`failed` of lazyCard). */
  partFailed(error: unknown): void {
    this.tell(error, { to: this.router.url, part: true });
  }

  /** An action asks for a part again: what was said of the last try goes, so that a second failure is news too. */
  partAsked(): void {
    if (untracked(this.note)?.part) this.note.set(null);
  }

  private tell(error: unknown, about: Omit<NotOpenedPage, 'why'>): void {
    const missing = error instanceof Error && NOT_LOADED.test(error.message);
    const late = error instanceof TooLate;
    const offline = late || error instanceof NoAnswer || (missing && this.offline());
    const page: NotOpenedPage = { ...about, why: offline ? 'offline' : 'failed' };
    this.note.set(page);
    if (missing && !offline) void this.renew(page);
    if (!missing && !late && !(error instanceof AuthError)) this.errors.handleError(error);
  }

  /**
   * A file of the app is gone. When the server has a new version, its page is loaded, after the question about what is typed. For a part of the open page the new
   * version is only offered: she stands in the middle of something there.
   */
  private async renew(page: NotOpenedPage): Promise<void> {
    const own = this.document.querySelector('script[type="module"][src]')?.getAttribute('src');
    let index: string;
    try {
      index = await (await this.owner.fetch('/', {}, SESSION_WAIT_MS)).text();
    } catch {
      if (this.note() === page) this.note.set({ ...page, why: 'offline' });
      return;
    }
    if (!own || index.includes(own) || this.note() !== page) return;
    const asked: NotOpenedPage = { ...page, why: 'version' };
    this.note.set(asked);
    if (!page.part && (await this.mayLoad()) && this.note() === asked) this.document.location.assign(page.to);
  }

  /** A full load loses what is typed, and what waits to be sent (core/offline-vault): both are asked for first. */
  private async mayLoad(): Promise<boolean> {
    if (!(await this.unsaved.mayLeave()) || !(await this.sessionEnd.mayLose())) return false;
    // She has answered: the browser does not ask once more when the page closes.
    await this.sessionEnd.lose();
    return true;
  }

  private offline(): boolean {
    return this.document.defaultView?.navigator.onLine === false;
  }
}
