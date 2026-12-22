import { DOCUMENT, DestroyRef, ErrorHandler, Injectable, inject, signal } from '@angular/core';
import { NavigationError, NavigationStart, Router } from '@angular/router';
import { AuthError, NoAnswer } from './auth/auth.service';

/** What a browser says of a part of the app that it could not load: Chromium, Firefox, Safari, and loadStyles. */
const NOT_LOADED = /dynamically imported module|Importing a module script failed|^The stylesheet .* did not load$/i;

/**
 * A page that did not open (#399): it is not on this device yet and there is no network, or the server is away. The page she is on stays, and the
 * frame around it says why until she tries again or the network is back. Any other error of a navigation is a defect and is reported as one.
 */
@Injectable({ providedIn: 'root' })
export class NavigationNote {
  private readonly window = inject(DOCUMENT).defaultView;
  private readonly errors = inject(ErrorHandler);
  /** 'offline': the page needs a connection; 'failed': it did not open although there is one. */
  readonly note = signal<'' | 'offline' | 'failed'>('');

  constructor() {
    const clear = () => this.note.set('');
    const starts = inject(Router).events.subscribe((event) => {
      if (event instanceof NavigationStart) clear();
    });
    this.window?.addEventListener('online', clear);
    inject(DestroyRef).onDestroy(() => {
      starts.unsubscribe();
      this.window?.removeEventListener('online', clear);
    });
  }

  failed(event: NavigationError): void {
    const error: unknown = event.error;
    const missing = error instanceof Error && NOT_LOADED.test(error.message);
    const offline = error instanceof NoAnswer || (missing && this.window?.navigator.onLine === false);
    this.note.set(offline ? 'offline' : 'failed');
    if (!missing && !(error instanceof AuthError)) this.errors.handleError(error);
  }
}
