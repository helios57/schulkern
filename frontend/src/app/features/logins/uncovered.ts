import { DOCUMENT, DestroyRef, inject, signal } from '@angular/core';
import type { LoginValue } from '../../../gen/schulkern/logins/v1/logins';

/** How long a password stays in sight before it is covered again (REQ-CUST-GOV-060). */
export const SHOWN_MS = 60 * 1000;

/**
 * The passwords somebody uncovered on a page, by service. Each is covered again after a minute, all of them as soon as the page is hidden (another tab,
 * another app, a locked screen), left or closed. They live in this object alone: nothing is written to the browser's storage or the address.
 * Create it in the constructor or a field of a component: it ends with it.
 */
export class Uncovered {
  private readonly document = inject(DOCUMENT);
  private readonly shown = signal<ReadonlyMap<string, readonly LoginValue[]>>(new Map());
  private readonly timers = new Map<string, ReturnType<typeof setTimeout>>();
  private ended = false;

  constructor() {
    const hidden = () => {
      if (this.document.visibilityState === 'hidden') this.coverAll();
    };
    const left = () => this.coverAll();
    this.document.addEventListener('visibilitychange', hidden);
    this.document.defaultView?.addEventListener('pagehide', left);
    inject(DestroyRef).onDestroy(() => {
      this.document.removeEventListener('visibilitychange', hidden);
      this.document.defaultView?.removeEventListener('pagehide', left);
      this.coverAll();
      this.ended = true;
    });
  }

  /** The services whose passwords are in sight. */
  open(): string[] {
    return [...this.shown().keys()];
  }

  /** The uncovered values of a service; undefined while it is covered. */
  of(serviceId: string): readonly LoginValue[] | undefined {
    return this.shown().get(serviceId);
  }

  /** Shows the values of a service for a minute; an answer that arrives while nobody looks at the page, or after the child was closed, is dropped. */
  show(serviceId: string, values: readonly LoginValue[]): void {
    if (this.ended || this.document.visibilityState === 'hidden') return;
    clearTimeout(this.timers.get(serviceId));
    this.shown.update((all) => new Map(all).set(serviceId, values));
    this.timers.set(
      serviceId,
      setTimeout(() => this.cover(serviceId), SHOWN_MS),
    );
  }

  cover(serviceId: string): void {
    clearTimeout(this.timers.get(serviceId));
    this.timers.delete(serviceId);
    this.shown.update((all) => new Map([...all].filter(([id]) => id !== serviceId)));
  }

  coverAll(): void {
    this.timers.forEach((t) => clearTimeout(t));
    this.timers.clear();
    this.shown.set(new Map());
  }
}
