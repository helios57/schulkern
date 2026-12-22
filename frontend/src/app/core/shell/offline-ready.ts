import { EnvironmentInjector, Injectable, inject, runInInjectionContext } from '@angular/core';
import { CanMatchFn, Route, Routes } from '@angular/router';
import { SessionStore } from '../rpc/session.store';

/**
 * The mark of a page that has to open without a network (#399): `data: OFFLINE_READY` on its route and on every route above it. While the
 * device is connected its code, texts and stylesheets are loaded ahead, for whoever may open it. The resolvers of a marked route load texts
 * and stylesheets only: they run ahead too.
 */
export const OFFLINE_READY = { offlineReady: true } as const;

/** Loads the marked pages of the signed-in area ahead, once per view. */
@Injectable()
export class OfflineReady {
  private readonly injector = inject(EnvironmentInjector);
  private readonly session = inject(SessionStore);
  private loaded: string | null = null;

  /** Called when a page has opened, so the pages behind it never wait for one that is only loaded ahead. */
  async load(routes: Routes): Promise<void> {
    const view = `${this.session.view()} ${this.session.features().join()}`;
    if (view === this.loaded || !this.session.connected()) return;
    this.loaded = view;
    try {
      await this.walk(routes);
    } catch {
      // The network went meanwhile: the next page that opens tries again.
      this.loaded = null;
    }
  }

  private async walk(routes: Routes): Promise<void> {
    for (const route of routes) {
      if (!route.data?.['offlineReady'] || !(await this.allowed(route))) continue;
      const run = <T>(load: () => T): T => runInInjectionContext(this.injector, load);
      await Promise.all(Object.values(route.resolve ?? {}).map((texts) => run(texts as () => unknown)));
      if (route.loadComponent) await run(route.loadComponent);
      const children = route.loadChildren ? ((await run(route.loadChildren as () => Promise<Routes>)) as Routes) : [];
      await this.walk([...children, ...(route.children ?? [])]);
    }
  }

  private async allowed(route: Route): Promise<boolean> {
    for (const guard of (route.canMatch ?? []) as CanMatchFn[]) {
      const answer = await runInInjectionContext(this.injector, () => (guard as (route: Route) => unknown)(route));
      if (answer !== true) return false;
    }
    return true;
  }
}
