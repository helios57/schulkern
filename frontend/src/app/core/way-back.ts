import { DOCUMENT, DestroyRef, Injectable, WritableSignal, inject } from '@angular/core';
import { NavigationCancel, NavigationEnd, NavigationError, NavigationStart, Router } from '@angular/router';

/** A page that was opened: its address with the search and filters it had last, and what the person had on the screen. */
interface Visit {
  readonly path: string;
  url: string;
  /** The page it was opened from; none for the first one of the tab. */
  readonly from: Visit | undefined;
  /** How far the content was scrolled when she left. */
  scroll: number;
  /** The choices of the page that its address does not hold (`keep`). */
  kept: ReadonlyMap<string, unknown>;
}

const pathOf = (url: string): string => url.split(/[?#]/)[0]!;

/** What a person does herself ends the return to the old place. */
const BY_HAND = ['wheel', 'touchstart', 'pointerdown', 'keydown'] as const;

/**
 * The way back (REQ-TECH-RPC-008, UJ-02.S110, issue #432). Every arrow back of Schulkern (a link that shows the icon `back`) names the page
 * above. When she came from that page, the arrow brings her to it as she left it, like the back button of the browser, which does the same:
 * the place, the search and filters, the chosen view and epoch. When she did not, it opens the page as any link does.
 *
 * It is one listener, so no page does anything for its arrow. A page whose choices are not in its address names them with `keep`. It holds
 * them in memory only, for as long as the signed-in area is on the screen and in one view.
 */
@Injectable({ providedIn: 'root' })
export class WayBack {
  private readonly router = inject(Router);
  private readonly document = inject(DOCUMENT);
  private readonly visits = new Map<number, Visit>();
  private readonly signals = new Map<string, WritableSignal<unknown>>();
  private current: Visit | undefined;
  /** The visit a navigation goes back to, while it runs. */
  private going: Visit | undefined;
  /** The visit the arrow asked for, until its navigation starts. */
  private asked: Visit | undefined;
  /** The open page is one she came back to. */
  private returned = false;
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
      else if (event instanceof NavigationCancel || event instanceof NavigationError) this.going = undefined;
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
      this.current.kept = new Map([...this.signals].map(([name, choice]) => [name, choice()]));
    }
    const restored = event.navigationTrigger === 'popstate' ? event.restoredState?.navigationId : undefined;
    const visit = this.asked ?? (restored === undefined ? undefined : this.visits.get(restored));
    this.asked = undefined;
    this.going = visit?.path === pathOf(event.url) ? visit : undefined;
  }

  private end(event: NavigationEnd, view: unknown): void {
    const url = event.urlAfterRedirects;
    const path = pathOf(url);
    const going = this.going?.path === path ? this.going : undefined;
    this.going = undefined;
    // The pages of another view are other pages, also at the same address.
    if (view !== this.view) {
      this.forget();
      this.view = view;
    }
    if (this.current?.path !== path) {
      this.returned = going !== undefined;
      this.current = going ?? { path, url, from: this.current, scroll: 0, kept: new Map() };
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
  }

  private clicked(event: MouseEvent): void {
    if (event.button !== 0 || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
    const link = (event.target as Element | null)?.closest<HTMLAnchorElement>('a[href]');
    if (!link?.querySelector('sk-icon[name="back"]') || !this.main()?.contains(link)) return;
    const visit = this.origin(new URL(link.href, this.document.baseURI).pathname);
    if (!visit) return;
    event.preventDefault();
    event.stopPropagation();
    this.asked = visit;
    void this.router.navigateByUrl(visit.url);
  }

  /**
   * The visit of the page above she came from: the one this page was opened from, now or, when she went on from here and returned
   * (offering, *Bearbeiten*, offering), the first time.
   */
  private origin(path: string): Visit | undefined {
    for (let v = this.current; v; v = v.from) {
      if (v.path === this.current!.path && v.from?.path === path) return v.from;
    }
    return undefined;
  }
}
