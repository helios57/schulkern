import { signal } from '@angular/core';
import type { PlaceChoice } from './place-filter';

/**
 * What a list is narrowed to, kept for this person and this list (REQ-CUST-GOV-050; UJ-17.S120). The choice stands at once; the saves go one
 * after the other, and a choice made while one runs is saved after it, so the last choice is the one that stays.
 */
export class KeptChoice {
  readonly picked = signal<PlaceChoice>({ siteId: '', levelId: '' });
  /** The last choice could not be saved: it stands on this page alone. */
  readonly failed = signal(false);
  /** The choice as it was saved last, "site level" by ID, '' before the first. */
  readonly saved = signal('');
  private touched = false;
  private running = false;

  constructor(private readonly save: (choice: PlaceChoice) => Promise<void>) {}

  /** What the server has kept; what somebody chose on this page stays when the list loads again. */
  open(scope: PlaceChoice | undefined): void {
    if (this.touched) return;
    this.touched = true;
    this.picked.set({ siteId: scope?.siteId ?? '', levelId: scope?.levelId ?? '' });
  }

  async pick(choice: PlaceChoice): Promise<void> {
    this.touched = true;
    this.picked.set(choice);
    this.failed.set(false);
    if (this.running) return;
    this.running = true;
    let done: PlaceChoice | null = null;
    while (done !== this.picked()) {
      done = this.picked();
      try {
        await this.save(done);
        this.saved.set(`${done.siteId} ${done.levelId}`);
      } catch (error) {
        console.warn('the choice of the site and the level was not kept', error);
        if (this.picked() === done) this.failed.set(true);
      }
    }
    this.running = false;
  }
}

/**
 * Runs a load one at a time; a wish while one runs leads to one more after it, so a burst of changes is two loads. Whoever waits for a wish waits
 * until it is answered, also when another load was running: what she saved before is in the list then. The load never fails.
 */
export function oneAtATime(load: () => Promise<void>): () => Promise<void> {
  let running: Promise<void> | undefined;
  let again = false;
  const run = async () => {
    while (again) {
      again = false;
      await load();
    }
    running = undefined;
  };
  return () => {
    again = true;
    return (running ??= run());
  };
}
