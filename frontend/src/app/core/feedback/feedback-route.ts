import { Injectable, signal } from '@angular/core';

/**
 * The route a page gives its feedback when its address cannot carry it (slice 2E.3; REQ-TECH-QA-011; UJ-13.S10): the
 * enrolments of an epoch are at `/modules/enrolments?epoch=<id>`, which the export would show as an ID; the page names
 * itself `/epochs/<number>/enrolments`, the way a tester and the AI session who reads the export think of it. A page sets
 * it once it knows what it shows and clears it when it goes; without one the feedback carries the address.
 */
@Injectable({ providedIn: 'root' })
export class FeedbackRoute {
  private readonly named = signal<string | null>(null);

  /** The route the page declared, or null. */
  readonly current = this.named.asReadonly();

  /** A page names its route; a route that is not a path is ignored. */
  set(route: string | null): void {
    this.named.set(route !== null && route.startsWith('/') ? route : null);
  }
}
