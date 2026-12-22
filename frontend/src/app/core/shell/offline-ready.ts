import { DOCUMENT, EnvironmentInjector, Injectable, inject, runInInjectionContext } from '@angular/core';
import { CanMatchFn, Route, Routes } from '@angular/router';
import type { Role } from '../../../gen/schulkern/core/v1/session';
import type { ViewGuard } from '../people/office';
import { SessionStore } from '../rpc/session.store';

export { OFFLINE_READY } from '../offline-mark';

/** Loads the marked pages of the signed-in area ahead, once per view. */
@Injectable()
export class OfflineReady {
  private readonly injector = inject(EnvironmentInjector);
  private readonly session = inject(SessionStore);
  private readonly window = inject(DOCUMENT).defaultView;
  private loaded: string | null = null;

  /** Called when a page has opened, so the pages behind it never wait for one that is only loaded ahead. */
  async load(routes: Routes): Promise<void> {
    const view = `${this.session.view()} ${this.session.features().join()}`;
    if (view === this.loaded || !this.session.connected() || this.saves()) return;
    this.loaded = view;
    try {
      await this.walk(routes);
    } catch {
      // The network went meanwhile: the next page that opens tries again.
      this.loaded = null;
    }
  }

  /**
   * Loads the page that an address has in a view, before anything of the open one is given up for it. Rejects when a part of it does not come.
   * `pages` are the routes of the signed-in area.
   */
  async loadPage(pages: Routes, address: string, view: Role): Promise<void> {
    await this.follow(pages, pages, address.split('/').filter(Boolean), view);
  }

  private async follow(pages: Routes, routes: Routes, address: string[], view: Role): Promise<boolean> {
    for (const route of routes) {
      const path = (route.path ?? '').split('/').filter(Boolean);
      const any = route.path === '**';
      if (!any && (path.length > address.length || !path.every((p, i) => p.startsWith(':') || p === address[i])))
        continue;
      const rest = any ? [] : address.slice(path.length);
      if ((route.pathMatch === 'full' && rest.length > 0) || !(await this.allowed(route, view))) continue;
      if (typeof route.redirectTo === 'string') {
        const to = route.redirectTo.split('/').filter(Boolean);
        return to.join('/') !== address.join('/') && this.follow(pages, pages, to, view);
      }
      // A page takes the whole address, only an area leaves some of it to its children.
      if (rest.length > 0 && !route.loadChildren && !route.children) continue;
      const children = await this.loadRoute(route);
      if (rest.length === 0 && children.length === 0) return true;
      if (await this.follow(pages, children, rest, view)) return true;
    }
    return false;
  }

  private async walk(routes: Routes): Promise<void> {
    for (const route of routes) {
      if (!route.data?.['offlineReady'] || !(await this.allowed(route, this.session.view()))) continue;
      await this.walk(await this.loadRoute(route));
    }
  }

  /** The code, texts and sheets of a route; its children are the answer. */
  private async loadRoute(route: Route): Promise<Routes> {
    const run = <T>(load: () => T): T => runInInjectionContext(this.injector, load);
    await Promise.all(Object.values(route.resolve ?? {}).map((texts) => run(texts as () => unknown)));
    if (route.loadComponent) await run(route.loadComponent);
    const children = route.loadChildren ? ((await run(route.loadChildren as () => Promise<Routes>)) as Routes) : [];
    return [...children, ...(route.children ?? [])];
  }

  /** Whether a route is one of a view. A guard that would switch her to another view is only asked what it fits. */
  private async allowed(route: Route, view: Role): Promise<boolean> {
    for (const guard of (route.canMatch ?? []) as (CanMatchFn & Partial<ViewGuard>)[]) {
      const answer = guard.fits
        ? guard.fits(view)
        : await runInInjectionContext(this.injector, () => (guard as (route: Route) => unknown)(route));
      if (answer !== true) return false;
    }
    return true;
  }

  /** She pays for what she loads and has told the device to spare it. */
  private saves(): boolean {
    const device = this.window?.navigator as { connection?: { saveData?: boolean } } | undefined;
    return device?.connection?.saveData === true;
  }
}
