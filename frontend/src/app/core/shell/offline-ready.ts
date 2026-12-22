import { DOCUMENT, EnvironmentInjector, Injectable, inject, runInInjectionContext } from '@angular/core';
import { CanMatchFn, Route, Routes } from '@angular/router';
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

  /** Whether the page belongs to the view she is in. A guard that would switch her to another view is only asked what it fits. */
  private async allowed(route: Route): Promise<boolean> {
    for (const guard of (route.canMatch ?? []) as (CanMatchFn & Partial<ViewGuard>)[]) {
      const answer = guard.fits
        ? guard.fits(this.session.view())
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
