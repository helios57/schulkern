import { signal } from '@angular/core';

/**
 * What a person types in a form with a save button. A letter typed while a save runs is not part of it: `mark` before the save and
 * `saved(mark)` after it keep the form dirty then, so no load overwrites the text and the form does not close over it.
 */
export class Typing {
  /** Something is typed that no save has taken. */
  readonly dirty = signal(false);
  private count = 0;

  touch(): void {
    this.count++;
    this.dirty.set(true);
  }

  /** The point a save that starts now carries. */
  mark(): number {
    return this.count;
  }

  /** The save that began at `mark` went through; false when more was typed since. */
  saved(mark: number): boolean {
    if (mark !== this.count) return false;
    this.dirty.set(false);
    return true;
  }

  /** The form starts anew. */
  reset(): void {
    this.dirty.set(false);
  }
}
