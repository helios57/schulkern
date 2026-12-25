import { DOCUMENT, DestroyRef, Signal, Type, effect, inject, signal, untracked } from '@angular/core';
import { DictionaryLoader, I18n } from './i18n/i18n';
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
  withTheConnection(() => void bring());
  return card.asReadonly();
}

/**
 * The texts that a card brings along, because the page around it does not load them: true once all are there. When the network was away while they loaded, they
 * come with the connection, like the card itself. Called where inject() works.
 */
export function cardTexts(
  ...parts: readonly (readonly [feature: string, loader: DictionaryLoader])[]
): Signal<boolean> {
  const i18n = inject(I18n);
  const ready = signal(false);
  const bring = async () => {
    if (untracked(ready)) return;
    try {
      await Promise.all(parts.map(([feature, loader]) => i18n.register(feature, loader)));
      ready.set(true);
    } catch (error) {
      console.warn('the texts of a card did not load', error);
    }
  };
  void bring();
  withTheConnection(() => void bring());
  return ready.asReadonly();
}

/** Calls `again` whenever the connection is back. The live connection may outlast a short gap, so the word of the device counts too. */
function withTheConnection(again: () => void): void {
  const view = inject(DOCUMENT).defaultView;
  view?.addEventListener('online', again);
  const back = inject(EventStream, { optional: true })?.snapshots.subscribe(again);
  inject(DestroyRef).onDestroy(() => {
    view?.removeEventListener('online', again);
    back?.unsubscribe();
  });
}
