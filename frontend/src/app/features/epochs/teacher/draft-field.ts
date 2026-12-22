import { computed, signal } from '@angular/core';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { Autosave } from '../plan/autosave';

/** A text as the server holds it, with its version (0 while none was saved). */
export interface SavedText {
  readonly text: string;
  readonly version: bigint;
}

/** True when the server refused a save because another person saved meanwhile (ABORTED "stale"): nothing was overwritten. */
export function isStale(error: unknown): boolean {
  return error instanceof GrpcError && error.code === GrpcStatus.ABORTED && error.message === 'stale';
}

/**
 * A text that saves as it is typed and has a limit (slice 2F.12): a text that is too long is not saved and stays on the screen with its
 * error, the saved one stays on the server. What another person saved is filled in unless this one is still being typed; when both changed
 * the text, the server refuses the older save, the typed text stays, `other` holds the saved one and the person decides (`keep`, `take`).
 */
export class DraftField {
  readonly text = signal('');
  readonly tooLong = computed(() => [...this.text().trim()].length > this.max);
  /** What another person saved while this text was typed; undefined while there is nothing to decide. */
  readonly other = signal<SavedText | undefined>(undefined);
  /** The version this screen's text is based on. */
  private version = 0n;
  /** The texts sent since the last answer: a save whose answer was lost may still be on the server. */
  private unanswered: string[] = [];
  private readonly autosave: Autosave;

  constructor(
    readonly max: number,
    save: (text: string, version: bigint) => Promise<SavedText>,
    /** Reads the saved text again, after a save was refused. */
    latest: () => Promise<SavedText>,
  ) {
    this.autosave = new Autosave(async () => {
      if (this.other()) return;
      const text = this.text().trim();
      const send = async (): Promise<void> => {
        this.unanswered.push(text);
        this.version = (await save(text, this.version)).version;
        this.unanswered = [];
      };
      try {
        await send();
      } catch (e) {
        if (!isStale(e)) throw e;
        const held = await latest();
        // Her own earlier save arrived, only its answer was lost: she goes on from it. Nobody else changed the text.
        const own = this.unanswered.slice(0, -1).includes(held.text);
        this.unanswered = [];
        if (!own) {
          this.other.set(held);
          return;
        }
        this.version = held.version;
        await send();
      }
    });
  }

  readonly state = () => this.autosave.state();

  type(text: string): void {
    this.text.set(text);
    if (!this.tooLong() && !this.other()) this.autosave.touch();
  }

  /** The connection is back: what could not be saved meanwhile is sent once. */
  resume(): void {
    if (this.autosave.pending && !this.autosave.running && !this.tooLong() && !this.other()) void this.autosave.flush();
  }

  /** The server's text after a load. An answer that is not newer than this screen, such as one read before the last save, changes nothing. */
  fill(server: SavedText): void {
    if (server.version <= this.version) return;
    const other = this.other();
    if (other) {
      if (server.version > other.version) this.other.set(server);
      return;
    }
    // What is typed and not saved stays; its save is refused as stale and the person decides.
    if (this.autosave.pending || this.tooLong()) return;
    this.version = server.version;
    this.text.set(server.text);
  }

  /** The typed text replaces what the other person saved. */
  keep(): void {
    const other = this.other();
    if (!other || this.tooLong()) return;
    this.version = other.version;
    this.other.set(undefined);
    this.autosave.touch();
  }

  /** The other person's text replaces the typed one. */
  take(): void {
    const other = this.other();
    if (!other) return;
    this.version = other.version;
    this.text.set(other.text);
    this.other.set(undefined);
  }
}
