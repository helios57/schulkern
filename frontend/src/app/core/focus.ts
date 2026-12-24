import { DestroyRef, Injector, afterNextRender } from '@angular/core';

/**
 * Moves the focus to a part of the component once the page is drawn, for example after a save that took the button she used. When the component
 * itself went meanwhile (a live change can come before the answer), nothing happens.
 */
export function focusAfterRender(injector: Injector, host: Element, selector: string): void {
  if (injector.get(DestroyRef).destroyed) return;
  afterNextRender(() => host.querySelector<HTMLElement>(selector)?.focus(), { injector });
}
