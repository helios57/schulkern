import { DOCUMENT, DestroyRef, Signal, Type, effect, inject, signal, untracked } from '@angular/core';
import { EventStream } from './rpc/events';

/**
 * A card that a page loads on its own, while `on` says so. When the network was away while it loaded, the page stays as it is, and the card comes with the
 * connection. Called where inject() works.
 */
export function lazyCard(
  load: () => Promise<Type<unknown>>,
  on: () => boolean = () => true,
): Signal<Type<unknown> | null> {
  const card = signal<Type<unknown> | null>(null);
  const bring = async () => {
    if (untracked(card) || !untracked(on)) return;
    try {
      const type = await load();
      if (untracked(on)) card.set(type);
    } catch (error) {
      console.warn('a card did not load', error);
    }
  };
  effect(() => {
    if (on()) void bring();
    else card.set(null);
  });
  // The live connection may outlast a short gap, so the word of the device counts too.
  const view = inject(DOCUMENT).defaultView;
  const again = () => void bring();
  view?.addEventListener('online', again);
  const back = inject(EventStream, { optional: true })?.snapshots.subscribe(again);
  inject(DestroyRef).onDestroy(() => {
    view?.removeEventListener('online', again);
    back?.unsubscribe();
  });
  return card.asReadonly();
}
