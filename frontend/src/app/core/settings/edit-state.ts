import { signal } from '@angular/core';
import { GrpcError } from 'nggorpc';
import { Attempt, contentOf } from '../rpc/attempt';
import { StaleSave } from './stale';

/**
 * The open form of a list of settings that are saved one by one (a line of the bus, a group of the care, a prepared message): the draft as
 * typed, what a save answered, and the key that makes a repeated save the same one. A live event reloads the list, never the draft.
 */
export class EditState<D extends object> {
  readonly draft = signal<D | null>(null);
  /** *Speichern* was clicked: from now on the fields say what is wrong. */
  readonly tried = signal(false);
  readonly saving = signal(false);
  /** The server's refusal: its message ("name_taken"), "" for none, "?" when it did not answer. */
  readonly refusal = signal('');
  readonly stale = new StaleSave();
  private readonly attempt = new Attempt();
  /** The draft as it was opened. */
  private was = '';
  /** What was opened while a save ran: it takes the place of the form once that has gone through. */
  private next: D | undefined;
  /** The save that is under way, false when it did not go through. */
  private sent: Promise<boolean> | undefined;

  open(draft: D): void {
    if (this.saving()) {
      this.next = draft;
      return;
    }
    this.reset();
    this.start(draft);
  }

  private start(draft: D): void {
    this.was = contentOf(draft);
    this.draft.set(draft);
  }

  /** Whether something typed would be lost now, also while it is being saved (Leave). */
  dirty(): boolean {
    const draft = this.draft();
    return draft !== null && contentOf(draft) !== this.was;
  }

  /** The save that is under way: whoever leaves in that moment waits for its answer (Leave). */
  settles(): Promise<boolean> | undefined {
    return this.saving() ? this.sent : undefined;
  }

  /** The person leaves without saving. */
  discard(): void {
    this.close();
  }

  close(): void {
    this.reset();
    this.draft.set(null);
  }

  /** Changes the draft. */
  set(patch: Partial<D>): void {
    this.draft.update((d) => d && { ...d, ...patch });
    this.refusal.set('');
  }

  /**
   * Runs a save of the draft; true when it went through and its form is still the open one. keyOf gives the idempotency key of what the save sends:
   * the same request again keeps its key, so a lost answer saves nothing twice, and any other one, also another command, has its own. A form that she opened meanwhile opens now, but never over a refusal: that one stays to be read.
   */
  run(save: (draft: D, keyOf: (request: object) => string) => Promise<void>): Promise<boolean> {
    const draft = this.draft();
    if (!draft || this.saving()) return Promise.resolve(false);
    return (this.sent = this.send(draft, save));
  }

  private async send(
    draft: D,
    save: (draft: D, keyOf: (request: object) => string) => Promise<void>,
  ): Promise<boolean> {
    this.saving.set(true);
    this.refusal.set('');
    this.stale.clear();
    try {
      await save(draft, (request) => this.attempt.keyFor('', contentOf(request)));
      this.attempt.done();
      if (!this.next) return true;
      this.reset();
      this.start(this.next);
      return false;
    } catch (error) {
      console.warn('saving failed', error);
      if (!this.stale.refused(error)) this.refusal.set(error instanceof GrpcError ? error.message || '?' : '?');
      return false;
    } finally {
      this.next = undefined;
      this.saving.set(false);
    }
  }

  private reset(): void {
    this.attempt.done();
    this.tried.set(false);
    this.refusal.set('');
    this.stale.clear();
  }
}
