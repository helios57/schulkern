import { DestroyRef, Injectable, inject, signal } from '@angular/core';
import { NavigationEnd, Router } from '@angular/router';
import { filter, take } from 'rxjs';
import { NavigationNote } from '../navigation-note';
import { PageOwner } from '../page-owner';
import { knownPush } from './push-known';

/** What the service worker says when somebody taps a push while the portal is open (push-worker.js). */
export interface TappedPush {
  type: 'push';
  title: string;
  /** A page of this portal, without its origin. */
  url: string;
}

/**
 * Where the browser keeps the notice of a push that was tapped while nobody was signed in, with the account it is for: the link in the email opens
 * another tab, and somebody else can sign in there.
 */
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
  private readonly owner = inject(PageOwner);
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

  /** The shell is there: from now on it shows a tapped push. One of hers that led to the sign-in opens now, one of somebody else is dropped. */
  begin(): void {
    this.shell = true;
    const { page, account } = this.take();
    if (!NOTICE.test(page) || account !== this.owner.account) return;
    this.router.events
      .pipe(
        filter((event) => event instanceof NavigationEnd),
        take(1),
      )
      .subscribe(() => void this.navigation.goTo(`/${page}`));
  }

  end(): void {
    this.shell = false;
    this.close();
  }

  /** Somebody who is not signed in wanted this page. */
  keep(page: string): void {
    const { account } = knownPush();
    // Without pushes to this browser nobody knows whose notice it is; she finds it in her list.
    if (!NOTICE.test(page) || !account) return;
    try {
      localStorage.setItem(KEPT, JSON.stringify({ page, account }));
    } catch {
      // Without a store she finds the notice in her list.
    }
  }

  private take(): { page: string; account: string } {
    try {
      const { page = '', account = '' } = JSON.parse(localStorage.getItem(KEPT) ?? '{}') as Record<string, string>;
      localStorage.removeItem(KEPT);
      return { page, account };
    } catch {
      return { page: '', account: '' };
    }
  }
}
