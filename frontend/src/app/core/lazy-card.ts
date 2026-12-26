import { DOCUMENT, DestroyRef, Signal, Type, effect, inject, signal, untracked } from '@angular/core';
import { ConnectionState, NG_GO_RPC_CLIENT } from 'nggorpc';
import { filter, skip } from 'rxjs';
import { DictionaryLoader, I18n } from './i18n/i18n';
import { inTime } from './page-owner';

/** How long an action waits for a part that has to be there before it can go on. */
export const PART_WAIT_MS = 10_000;

/**
 * A part that a page or the shell loads on its own, while `on` says so. When the network or the server was away while it loaded, the page stays as it is, and the
 * part comes with the connection. Called where inject() works.
 *
 * An action that waits for its part (a prompt whose answer it needs) must not wait for a file that is gone or a network that hangs: it says so with `failed`, which
 * is called when the part did not come, after PART_WAIT_MS at the latest, and ends the action.
 */
export function lazyCard<T>(
  load: () => Promise<Type<T>>,
  on: () => boolean = () => true,
  failed?: (error: unknown) => void,
): Signal<Type<T> | null> {
  const card = signal<Type<T> | null>(null);
  const bring = untilThere(async () => {
    if (untracked(card) || !untracked(on)) return;
    try {
      const type = await (failed ? inTime(load(), PART_WAIT_MS) : load());
      if (untracked(on)) card.set(type);
    } catch (error) {
      if (untracked(on)) failed?.(error);
      throw error;
    }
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
  onConnection(() => void bring());
  return bring;
}

/** Calls `again` whenever the connection of the page is back, whoever was away. Called where inject() works. */
export function onConnection(again: () => void): void {
  const view = inject(DOCUMENT).defaultView;
  view?.addEventListener('online', again);
  // The first state is the one of now, no news.
  const back = inject(NG_GO_RPC_CLIENT, { optional: true })
    ?.connectionState$?.pipe(
      skip(1),
      filter((state) => state === ConnectionState.Connected),
    )
    .subscribe(() => again());
  inject(DestroyRef).onDestroy(() => {
    view?.removeEventListener('online', again);
    back?.unsubscribe();
  });
}
