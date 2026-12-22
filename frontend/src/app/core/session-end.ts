import { Injectable, inject } from '@angular/core';
import { Unsaved } from './unsaved';

/**
 * The end of a session in this tab: she signed out, or the server ended it. What waits for her ends with it: the question for her second
 * factor with the command behind it, which would go out in the name of whoever signs in next, and what holds her back on a page. Everything
 * else a page keeps of a person goes when another one signs in: her page is loaded anew (PageOwner).
 */
@Injectable({ providedIn: 'root' })
export class SessionEnd {
  private readonly unsaved = inject(Unsaved);
  /** No session of this page is open: she signed out, or the server ended it. */
  ended = false;

  private readonly waiting: (() => void)[] = [];

  /** Something else that waits for her and must end with her session (StepUp, which is loaded with the signed-in area). */
  onEnd(end: () => void): void {
    this.waiting.push(end);
  }

  began(): void {
    this.ended = false;
  }

  end(): void {
    this.ended = true;
    this.waiting.forEach((end) => end());
    this.unsaved.release();
  }
}
