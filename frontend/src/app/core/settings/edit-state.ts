import { signal } from '@angular/core';
import { GrpcError } from 'nggorpc';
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
  private key = '';

  open(draft: D): void {
    this.reset();
    this.draft.set(draft);
  }

  close(): void {
    this.reset();
    this.draft.set(null);
  }

  /** Changes the draft; what is saved then is another command than the one before. */
  set(patch: Partial<D>): void {
    this.draft.update((d) => d && { ...d, ...patch });
    this.key = crypto.randomUUID();
    this.refusal.set('');
  }

  /** Runs a save of the draft; true when it went through. The same draft again keeps its key, so a lost answer saves nothing twice. */
  async run(save: (draft: D, key: string) => Promise<void>): Promise<boolean> {
    const draft = this.draft();
    if (!draft || this.saving()) return false;
    const key = this.key;
    this.saving.set(true);
    this.refusal.set('');
    this.stale.clear();
    try {
      await save(draft, key);
      return true;
    } catch (error) {
      console.warn('saving failed', error);
      if (!this.stale.refused(error)) this.refusal.set(error instanceof GrpcError ? error.message || '?' : '?');
      return false;
    } finally {
      this.saving.set(false);
    }
  }

  private reset(): void {
    this.key = crypto.randomUUID();
    this.tried.set(false);
    this.refusal.set('');
    this.stale.clear();
  }
}
