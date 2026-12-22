import { Injectable } from '@angular/core';

/**
 * A page with typed text that is not saved. It asks before the person goes elsewhere or signs out. A session that has ended, a sign-out that
 * was answered and the end of a personal session on a shared tablet are never held back: release() comes first.
 */
@Injectable({ providedIn: 'root' })
export class Unsaved {
  private page: (() => boolean | Promise<boolean>) | undefined;
  /** Nothing is held any more: the session ends. */
  released = false;

  /** The page that asks; returns how it leaves again. */
  watch(ask: () => boolean | Promise<boolean>): () => void {
    this.page = ask;
    this.released = false;
    return () => {
      if (this.page === ask) this.page = undefined;
    };
  }

  /** Whether the person may go; the page asks her when something is not saved. */
  async mayLeave(): Promise<boolean> {
    return (await this.page?.()) ?? true;
  }

  release(): void {
    this.released = true;
  }
}
