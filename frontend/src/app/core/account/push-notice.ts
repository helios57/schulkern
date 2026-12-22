import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NavigationEnd, Router } from '@angular/router';
import { filter, take } from 'rxjs';
import { NavigationNote } from '../navigation-note';

/** What the service worker says when somebody taps a push while the portal is open (push-worker.js). */
export interface TappedPush {
  type: 'push';
  title: string;
  /** A page of this portal, without its origin. */
  url: string;
}

/** Where the browser keeps the notice of a push that was tapped while nobody was signed in: the link in the email opens another tab. */
const KEPT = 'schulkern.push.open';
const NOTICE = /^notifications\/[\w-]{36}$/;

/**
 * A push that was tapped while the portal is open. The page never moves by itself, because a form can be half written there: the shell shows the
 * notice with a link, and the way there asks like every other one. Without the shell (nobody is signed in) the page goes there at once, which
 * leads to the sign-in first.
 */
@Injectable({ providedIn: 'root' })
export class PushNotice {
  private readonly router = inject(Router);
  private readonly navigation = inject(NavigationNote);
  readonly tapped = signal<TappedPush | undefined>(undefined);
  private shell = false;

  constructor() {
    if (!('serviceWorker' in navigator)) return;
    const hear = ({ data }: MessageEvent<TappedPush | undefined>): void => {
      if (data?.type !== 'push') return;
      if (this.shell) this.tapped.set(data);
      else void this.navigation.goTo(data.url);
    };
    navigator.serviceWorker.addEventListener('message', hear);
    // The app lives as long as the page; a test does not, and its page would answer the taps of the next one.
    inject(DestroyRef).onDestroy(() => navigator.serviceWorker.removeEventListener('message', hear));
    // Messages that came before the listener are delivered now.
    navigator.serviceWorker.startMessages();
  }

  close(): void {
    this.tapped.set(undefined);
  }

  /** The shell is there: from now on it shows a tapped push. One that led to the sign-in opens now. */
  begin(): void {
    this.shell = true;
    const kept = this.take();
    if (!NOTICE.test(kept)) return;
    this.router.events
      .pipe(
        filter((event) => event instanceof NavigationEnd),
        take(1),
      )
      .subscribe(() => void this.navigation.goTo(`/${kept}`));
  }

  end(): void {
    this.shell = false;
    this.close();
  }

  /** Somebody who is not signed in wanted this page. */
  keep(page: string): void {
    if (!NOTICE.test(page)) return;
    try {
      localStorage.setItem(KEPT, page);
    } catch {
      // Without a store she finds the notice in her list.
    }
  }

  private take(): string {
    try {
      const page = localStorage.getItem(KEPT) ?? '';
      localStorage.removeItem(KEPT);
      return page;
    } catch {
      return '';
    }
  }
}
