import { EnvironmentInjector, inject, runInInjectionContext } from '@angular/core';
import { ActivatedRouteSnapshot, CanDeactivateFn, Route } from '@angular/router';
import { SessionEnd } from './session-end';

const routes = (route: ActivatedRouteSnapshot | null): Route[] =>
  route ? [...(route.routeConfig ? [route.routeConfig] : []), ...route.children.flatMap(routes)] : [];

/**
 * The guard of a page with typed text: it asks only once the page she goes to is on the device. Otherwise she would give her words up for a
 * page that does not open. The resolvers of the pages load texts and stylesheets, so they may run twice.
 */
export const afterLoading =
  <T>(ask: CanDeactivateFn<T | null>): CanDeactivateFn<T | null> =>
  async (page, route, state, next) => {
    const injector = inject(EnvironmentInjector);
    const here = new Set(routes(state.root));
    // Whose session has ended leaves at once, whether or not the sign-in page is here; the screen is empty already.
    for (const to of inject(SessionEnd).ended ? [] : routes(next.root)) {
      if (here.has(to)) continue;
      await runInInjectionContext(injector, () =>
        Promise.all([
          to.loadComponent?.(),
          ...Object.values(to.resolve ?? {}).map((texts) => (texts as () => unknown)()),
        ]),
      );
    }
    return runInInjectionContext(injector, () => ask(page, route, state, next)) as Promise<boolean>;
  };
