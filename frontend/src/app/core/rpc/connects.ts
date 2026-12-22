import { DestroyRef, Signal, inject, signal } from '@angular/core';
import { ConnectionState, NG_GO_RPC_CLIENT } from 'nggorpc';

/** Moves each time the socket is connected (again): a form that saves as it is typed sends then what it could not save meanwhile. */
export function injectConnects(): Signal<number> {
  const connects = signal(0);
  const sub = inject(NG_GO_RPC_CLIENT).connectionState$.subscribe((state) => {
    if (state === ConnectionState.Connected) connects.update((n) => n + 1);
  });
  inject(DestroyRef).onDestroy(() => sub.unsubscribe());
  return connects.asReadonly();
}
