import { DOCUMENT, DestroyRef, Signal, Type, effect, inject, signal, untracked } from '@angular/core';
import { ConnectionState, NG_GO_RPC_CLIENT } from 'nggorpc';
import { filter, skip } from 'rxjs';
import { DictionaryLoader, I18n } from './i18n/i18n';

/**
 * A part that a page or the shell loads on its own, while `on` says so. When the network or the server was away while it loaded, the page stays as it is, and the
 * part comes with the connection. Called where inject() works.
 */
export function lazyCard<T>(load: () => Promise<Type<T>>, on: () => boolean = () => true): Signal<Type<T> | null> {
  const card = signal<Type<T> | null>(null);
  const bring = untilThere(async () => {
    if (untracked(card) || !untracked(on)) return;
    const type = await load();
    if (untracked(on)) card.set(type);
  });
  effect(() => {
    if (on()) void bring();
    else card.set(null);
  });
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
  const bring = untilThere(async () => {
    if (untracked(ready)) return;
    await Promise.all(parts.map(([feature, loader]) => i18n.register(feature, loader)));
    ready.set(true);
  });
  void bring();
  return ready.asReadonly();
}

/**
 * Asks again whenever the connection is back: the socket of the page after a gap, whoever was away, the network or only the server. The socket may outlast a short
 * gap of the network, so the word of the device counts too. A connection that comes back while the last try still hangs in the gap is not missed.
 */
function untilThere(ask: () => Promise<void>): () => Promise<void> {
  let asking = false;
  let again = false;
  const bring = async () => {
    again = asking;
    if (asking) return;
    asking = true;
    do {
      again = false;
      await ask().catch((error: unknown) => console.warn('a part of the page did not load', error));
    } while (again);
    asking = false;
  };
  const view = inject(DOCUMENT).defaultView;
  view?.addEventListener('online', bring);
  // The first state is the one of now, no news.
  const back = inject(NG_GO_RPC_CLIENT, { optional: true })
    ?.connectionState$?.pipe(
      skip(1),
      filter((state) => state === ConnectionState.Connected),
    )
    .subscribe(() => void bring());
  inject(DestroyRef).onDestroy(() => {
    view?.removeEventListener('online', bring);
    back?.unsubscribe();
  });
  return bring;
}
