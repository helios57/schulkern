import { DestroyRef, effect, inject, signal, untracked } from '@angular/core';
import { NavigationExtras, Router } from '@angular/router';

/** Where a page leads by itself. */
export interface OwnTarget {
  readonly commands: readonly unknown[];
  readonly extras: NavigationExtras;
}

/**
 * The navigation a page makes by itself after an answer: the address of what was just saved or loaded, or the way back after a save. The router
 * knows one navigation at a time and the newest wins, so such a navigation would call off the link she clicked meanwhile. It waits until none is
 * under way, is made up only then (`target`), and goes with the page. A later one takes the place of one that still waits. The promise ends with
 * it, also when it was called off, and fails when the page could not be opened.
 */
export function injectOwnNavigation(): (target: () => OwnTarget) => Promise<void> {
  const router = inject(Router);
  const destroyed = inject(DestroyRef);
  const waiting = signal<{ target: () => OwnTarget; done: () => void; fail: (error: unknown) => void } | undefined>(
    undefined,
  );
  effect(() => {
    const next = waiting();
    if (!next || router.currentNavigation()) return;
    untracked(() => {
      waiting.set(undefined);
      const { commands, extras } = next.target();
      router.navigate([...commands], extras).then(next.done, next.fail);
    });
  });
  destroyed.onDestroy(() => waiting()?.done());
  return (target) =>
    new Promise((done, fail) => {
      if (destroyed.destroyed) return done();
      waiting()?.done();
      waiting.set({ target, done, fail });
    });
}
