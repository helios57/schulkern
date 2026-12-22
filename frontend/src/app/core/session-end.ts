import { Injectable, inject } from '@angular/core';
import { StepUp } from './auth/step-up';
import { Unsaved } from './unsaved';

/**
 * The end of a session in this tab: she signed out, or the server ended it. What waits for her ends with it: the question for her second
 * factor with the command behind it, which would go out in the name of whoever signs in next, and what holds her back on a page. Everything
 * else a page keeps of a person goes when another one signs in: SessionStore.start loads the page anew for her.
 */
@Injectable({ providedIn: 'root' })
export class SessionEnd {
  private readonly stepUp = inject(StepUp);
  private readonly unsaved = inject(Unsaved);

  end(): void {
    this.stepUp.end();
    this.unsaved.release();
  }
}
