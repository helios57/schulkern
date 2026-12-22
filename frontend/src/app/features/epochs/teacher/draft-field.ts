import { computed, signal } from '@angular/core';
import { Autosave } from '../plan/autosave';

/**
 * A text that saves as it is typed and has a limit (slice 2F.12): a text that is too long is not saved and stays on the screen with its
 * error, the saved one stays on the server. What another person saved is filled in unless this one is still being typed.
 */
export class DraftField {
  readonly text = signal('');
  readonly tooLong = computed(() => [...this.text().trim()].length > this.max);
  /** The text as the server holds it, as far as this screen knows. */
  private known = '';
  private readonly autosave: Autosave;

  constructor(
    readonly max: number,
    save: (text: string) => Promise<string>,
    locked: readonly string[] = [],
  ) {
    this.autosave = new Autosave(async () => {
      this.known = await save(this.text().trim());
    }, locked);
  }

  readonly state = () => this.autosave.state();

  type(text: string): void {
    this.text.set(text);
    if (!this.tooLong()) this.autosave.touch();
  }

  /** The server's text after a load. */
  fill(server: string): void {
    if (server === this.known && this.text() !== '') return;
    this.known = server;
    if (!this.autosave.pending && !this.tooLong()) this.text.set(server);
  }
}
