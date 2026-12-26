import { DOCUMENT, DestroyRef, Injectable, WritableSignal, inject, signal } from '@angular/core';
import { NavigationCancel, NavigationEnd, NavigationError, NavigationStart, Router } from '@angular/router';
import { I18n } from './i18n/i18n';

/** A page that was opened: its address with the search and filters it had last, and what the person had on the screen. */
interface Visit {
  readonly path: string;
  url: string;
  /** What the arrow back calls it; empty until it is left. */
  name: string;
  /** The page it was opened from; none for the first one of the tab. */
  readonly from: Visit | undefined;
  /** How far the content was scrolled when she left. */
  scroll: number;
  /** She came here by the button of a notice (`pass`). */
  readonly led: boolean;
  /** The choices of the page that its address does not hold (`keep`). */
  kept: ReadonlyMap<string, unknown>;
}

const pathOf = (url: string): string => url.split(/[?#]/)[0]!;

/** The list of the notices (core/notifications). */
const NOTICES = '/notifications';

/** What a person does herself ends the return to the old place. */
const BY_HAND = ['wheel', 'touchstart', 'pointerdown', 'keydown'] as const;

/**
 * The way back (REQ-TECH-RPC-008, UJ-02.S110, issue 432). Every arrow back of Schulkern (`a[sk-back]`, core/back-link.ts) leads to the page she
 * came from, by its name and as she left it, like the back button of the browser, which does the same: the place, the search and filters, the
 * chosen view and epoch. When she came from none, the arrow is the link to the page above that it is written as.
 *
 * It never leads round in a circle: a page she went back to has the way back it had before, a page she opens again on the way too, and a form
 * that was left by saving it (`replaceUrl`) is no page to come back to.
 *
 * A page whose choices are not in its address names them with `keep`, one whose view has another name than its heading with `call`. All of it
 * is in memory only, for as long as the signed-in area is on the screen and in one view.
 */
@Injectable({ providedIn: 'root' })
export class WayBack {
  private readonly router = inject(Router);
  private readonly document = inject(DOCUMENT);
  private readonly i18n = inject(I18n);
  private readonly visits = new Map<number, Visit>();
  private readonly signals = new Map<string, WritableSignal<unknown>>();
  /** The name the open page gives the view it shows. */
  private named: (() => string) | undefined;
  private readonly origin = signal('');
  /** The name of the page she came from; empty for a page that was opened directly. */
  readonly from = this.origin.asReadonly();
  private current: Visit | undefined;
  /** The visit a navigation goes back to, while it runs. */
  private going: Visit | undefined;
  /** The visit the arrow asked for, until its navigation starts. */
  private asked: Visit | undefined;
  /** The open page is one she came back to. */
  private returned = false;
  /** The running navigation puts the new page in the place of the open one. */
  private replaces = false;
  /** The page the next one goes back to instead of the open one (`pass`). */
  private passed: Visit | undefined;
  private readonly noticed = signal(false);
  /** She came to the open page by the button of a notice: the frame shows the arrow, because many of these pages have none (UJ-11.S70). */
  readonly toNotices = this.noticed.asReadonly();
  private view: unknown;
  private main: () => HTMLElement | undefined = () => undefined;
  private stop: () => void = () => undefined;

  /** Follows the pages of the signed-in area until the returned function is called; `view` is the view of a person with several roles. */
  begin(main: () => HTMLElement | undefined, view: () => unknown): () => void {
    this.main = main;
    this.view = view();
    const followed = this.router.events.subscribe((event) => {
      if (event instanceof NavigationStart) this.start(event);
      else if (event instanceof NavigationEnd) this.end(event, view());
      else if (event instanceof NavigationCancel || event instanceof NavigationError)
        this.going = this.passed = undefined;
    });
    // Before the link itself: it would open the page above as a new one.
    const clicked = (event: MouseEvent) => this.clicked(event);
    this.document.addEventListener('click', clicked, true);
    return () => {
      followed.unsubscribe();
      this.document.removeEventListener('click', clicked, true);
      this.stop();
      this.forget();
      this.main = () => undefined;
    };
  }

  /** Keeps a choice of the page that its address does not hold, and sets it again when she comes back; called while the page is built. */
  keep<T>(name: string, choice: WritableSignal<T>): void {
    const kept = (this.going ?? this.current)?.kept;
    if (kept?.has(name)) choice.set(kept.get(name) as T);
    this.signals.set(name, choice as WritableSignal<unknown>);
    inject(DestroyRef).onDestroy(() => {
      // Another page may have named its own choice so meanwhile.
      if (Object.is(this.signals.get(name), choice)) this.signals.delete(name);
    });
  }

  /** Names the view the page shows when it is another than its heading, e.g. *Nach Zeitfenstern*; empty for the heading. Called while it is built. */
  call(name: () => string): void {
    this.named = name;
    inject(DestroyRef).onDestroy(() => {
      if (this.named === name) this.named = undefined;
    });
  }

  /**
   * Goes back to the page she came from, as the arrow back does, when it is the one at `path`: for something she opened there and is done
   * with here. False when she came from elsewhere; the page then stays.
   */
  back(path: string): boolean {
    const visit = this.current?.from;
    if (visit?.path !== path) return false;
    this.asked = visit;
    void this.router.navigateByUrl(visit.url);
    return true;
  }

  /** The open page only leads on: the next one goes back to the page at `path`, as she left it when she came from there, else under this name. */
  pass(path: string, name: string): void {
    const from = this.current?.from;
    this.passed =
      from?.path === path ? from : { path, url: path, name, from: undefined, led: false, scroll: 0, kept: new Map() };
  }

  /** A new page starts at its top; one she came back to at the place she left, as soon as its content is there. */
  land(main: HTMLElement): void {
    this.stop();
    const place = this.returned ? (this.current?.scroll ?? 0) : 0;
    main.scrollTo(0, place);
    if (place === 0 || typeof ResizeObserver === 'undefined') return;
    // The content comes from the server piece by piece: the place is taken again with each, until she moves herself.
    const grown = new ResizeObserver(() => main.scrollTo(0, place));
    for (const part of main.children) grown.observe(part);
    const end = () => {
      grown.disconnect();
      for (const name of BY_HAND) this.document.removeEventListener(name, end, true);
    };
    for (const name of BY_HAND) this.document.addEventListener(name, end, { capture: true, passive: true });
    this.stop = end;
  }

  private start(event: NavigationStart): void {
    if (this.current) {
      this.current.scroll = this.main()?.scrollTop ?? 0;
      this.current.name = this.nameOf(this.current.path);
      this.current.kept = new Map([...this.signals].map(([name, choice]) => [name, choice()]));
    }
    const restored = event.navigationTrigger === 'popstate' ? event.restoredState?.navigationId : undefined;
    const visit = this.asked ?? (restored === undefined ? undefined : this.visits.get(restored));
    this.asked = undefined;
    this.replaces = this.router.currentNavigation()?.extras.replaceUrl === true;
    this.going = visit?.path === pathOf(event.url) ? visit : undefined;
  }

  private end(event: NavigationEnd, view: unknown): void {
    const url = event.urlAfterRedirects;
    const path = pathOf(url);
    const going = this.going?.path === path ? this.going : undefined;
    const passed = this.passed;
    this.going = this.passed = undefined;
    // The pages of another view are other pages, also at the same address.
    if (view !== this.view) {
      this.forget();
      this.view = view;
    }
    if (this.current?.path !== path) {
      this.returned = going !== undefined;
      this.current = going ?? {
        path,
        url,
        name: '',
        from: passed ?? this.openedFrom(path),
        led: passed?.path === NOTICES,
        scroll: 0,
        kept: new Map(),
      };
      this.origin.set(this.current.from ? this.current.from.name || this.i18n.t('shell.back') : '');
      this.noticed.set(this.current.led);
    }
    this.current.url = url;
    this.visits.set(event.id, this.current);
  }

  private forget(): void {
    this.visits.clear();
    this.current = undefined;
    this.going = undefined;
    this.asked = undefined;
    this.returned = false;
    this.origin.set('');
    this.noticed.set(false);
  }

  /** The heading, or what the page calls itself; the greeting of the start page is no name. */
  private nameOf(path: string): string {
    if (path === '/') return this.i18n.t('shell.nav.start');
    return this.named?.() || (this.main()?.querySelector('h1')?.textContent?.trim() ?? '');
  }

  /** The page a new one is opened from: the open one, or what that one was opened from when it is replaced; for a page she was on already, what it had. */
  private openedFrom(path: string): Visit | undefined {
    for (let v = this.current; v; v = v.from) if (v.path === path) return v.from;
    return this.replaces ? this.current?.from : this.current;
  }

  private clicked(event: MouseEvent): void {
    if (event.button !== 0 || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
    const link = (event.target as Element | null)?.closest<HTMLAnchorElement>('a[href]');
    const visit = this.current?.from;
    if (!visit || !link?.hasAttribute('sk-back') || !this.main()?.contains(link)) return;
    event.preventDefault();
    event.stopPropagation();
    this.asked = visit;
    void this.router.navigateByUrl(visit.url);
  }
}
