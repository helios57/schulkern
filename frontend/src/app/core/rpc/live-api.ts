import { DestroyRef, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { EventStream } from './events';

/**
 * Tells of each load of a page whether it is still the newest one: `const newest = this.loads();` before the question, and `if (!newest()) return;`
 * after the answer, so an older answer never replaces a newer one.
 */
export function newestOf(): () => () => boolean {
  let last = 0;
  return () => {
    const mine = ++last;
    return () => mine === last;
  };
}

/**
 * What the API service of a feature has in common: the transport, and `changes`, which moves with every live event of the given types and
 * every reload the stream asks for, so an open page reads its list again.
 */
export abstract class LiveApi {
  protected readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  readonly changes = signal(0);

  constructor(...events: string[]) {
    const stream = inject(EventStream, { optional: true });
    const bump = () => this.changes.update((n) => n + 1);
    const subs = [...events.map((type) => stream?.of(type).subscribe(bump)), stream?.snapshots.subscribe(bump)];
    inject(DestroyRef).onDestroy(() => subs.forEach((s) => s?.unsubscribe()));
  }
}
