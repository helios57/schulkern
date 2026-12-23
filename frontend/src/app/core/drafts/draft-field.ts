import { computed, signal } from '@angular/core';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { Autosave } from './autosave';

/** A text as the server holds it, with its version (0 while none was saved) and, where it is known, who saved it. */
export interface SavedText {
  readonly text: string;
  readonly version: bigint;
  readonly by?: string;
}

/** True when the server refused a save because another person saved meanwhile (ABORTED "stale"): nothing was overwritten. */
export function isStale(error: unknown): boolean {
  return error instanceof GrpcError && error.code === GrpcStatus.ABORTED && error.message === 'stale';
}

/**
 * A text that saves as it is typed and has a limit (slice 2F.12): a text that is too long is not saved and stays on the screen with its
 * error, the saved one stays on the server. What another person saved is filled in unless this one is still being typed; when both changed
 * the text, the server refuses the older save, the typed text stays, `other` holds the saved one and the person decides (`keep`, `take`).
 * Where several texts share one version (the parts of a block of a template, slice 6B.2), a save of another part makes this one's version
 * old without touching its text: that is no conflict, and the text is saved on the new version. While somebody is in the text (`hold`: the
 * focus, or an editor she opened) it never changes under her hands, also when she has typed nothing yet: what another person saved is offered.
 */
export class DraftField {
  readonly text = signal('');
  readonly tooLong = computed(() => [...this.text().trim()].length > this.max);
  /** What another person saved while this text was typed; undefined while there is nothing to decide. */
  readonly other = signal<SavedText | undefined>(undefined);
  /** The version this screen's text is based on, and the text the server held then. */
  private version = 0n;
  private readonly base = signal('');
  /** The text on the screen is another one than the saved one it is based on. */
  readonly changed = computed(() => this.text().trim() !== this.base());
  /** The texts sent since the last answer: a save whose answer was lost may still be on the server. */
  private unanswered: string[] = [];
  private readonly autosave: Autosave;
  /** Typed since the last save: the save waits for the pause, or for `submit`. */
  private waiting = false;
  private timer: ReturnType<typeof setTimeout> | undefined;
  private holding = false;
  /** What stands there under the same version now, while somebody is in the text: a draft that is made anew. */
  private late: SavedText | undefined;
  /** Takes back what waits to be sent. */
  private stop = new AbortController();

  constructor(
    readonly max: number,
    /** Saves the text on a version; `stop` takes it back while it waits. */
    save: (text: string, version: bigint, stop: AbortSignal) => Promise<SavedText>,
    /** Reads the saved text again, after a save was refused. */
    latest: () => Promise<SavedText>,
    /** How long typing pauses before the text is saved, in milliseconds; 0 saves with every letter, Infinity only with `submit`. */
    private readonly pause = 0,
  ) {
    this.autosave = new Autosave(async () => {
      if (this.other()) return;
      const text = this.text().trim();
      const stop = this.stop.signal;
      const send = async (): Promise<void> => {
        this.unanswered.push(text);
        this.version = (await save(text, this.version, stop)).version;
        this.base.set(text);
        this.unanswered = [];
      };
      // Each round goes on from a newer version whose text is this person's own or untouched; a text that both changed ends it.
      for (;;) {
        try {
          return await send();
        } catch (e) {
          if (!isStale(e)) throw e;
          const held = await latest();
          stop.throwIfAborted();
          // Her own earlier save arrived, only its answer was lost, or somebody saved another part: nobody else changed the text.
          const own = held.text === this.base() || this.unanswered.slice(0, -1).includes(held.text);
          this.unanswered = [];
          if (!own || held.version <= this.version) {
            this.other.set(held);
            return;
          }
          this.version = held.version;
          this.base.set(held.text);
        }
      }
    });
  }

  readonly state = () => this.autosave.state();

  /** Typed and not saved yet: the server's state never overwrites the screen. */
  get pending(): boolean {
    return this.waiting || this.autosave.pending;
  }

  type(text: string): void {
    this.late = undefined;
    this.text.set(text);
    this.stopTimer();
    if (this.tooLong() || this.other()) return;
    if (!this.pause) {
      this.autosave.touch();
      return;
    }
    this.waiting = true;
    if (Number.isFinite(this.pause)) this.timer = setTimeout(() => this.submit(), this.pause);
  }

  /** Saves what is typed now. */
  submit(): void {
    this.stopTimer();
    if (!this.tooLong() && !this.other()) this.autosave.touch();
  }

  /** The person leaves the field or the page: what waits for the pause is saved now. */
  leave(): void {
    if (this.waiting && Number.isFinite(this.pause)) this.submit();
  }

  /** Somebody is in the text, or leaves it: what was offered to her and she did not touch is taken over then. */
  hold(on: boolean): void {
    this.holding = on;
    if (on) return;
    if (this.other() && !this.changed()) this.take();
    const late = this.late;
    this.late = undefined;
    if (late) this.renew(late);
  }

  /** Saves what is typed and waits for the answer; false when something is not saved: a refusal, two people at once, a text too long. */
  async settle(): Promise<boolean> {
    if (this.other() && !this.changed()) this.take();
    if (this.tooLong() || this.other()) return false;
    if (this.waiting) this.submit();
    await this.autosave.idle();
    // A save that failed is tried once more: leaving is a good moment.
    if (this.autosave.pending) await this.autosave.flush();
    return !this.pending && !this.other() && !this.tooLong();
  }

  /** The person lets her words go: the saved text stands again, and leaving saves nothing. */
  discard(): void {
    this.stopTimer();
    this.autosave.drop();
    if (this.other()) this.take();
    else this.text.set(this.base());
  }

  /** Lets the words go for good: also a save that waits for the connection is taken back. */
  cancel(): void {
    this.stop.abort();
    this.stop = new AbortController();
    this.discard();
  }

  private stopTimer(): void {
    clearTimeout(this.timer);
    this.waiting = false;
  }

  /** The connection is back: what could not be saved meanwhile is sent once. */
  resume(): void {
    if (this.autosave.pending && !this.autosave.running && !this.tooLong() && !this.other()) void this.autosave.flush();
  }

  /**
   * The server's text after a load. An answer that is older than this screen, such as one read before the last save, changes nothing. Under the
   * same version only a draft can be another text: one that Schulkern makes and nobody saved, or that stands again after a text was emptied.
   */
  fill(server: SavedText): void {
    if (server.version < this.version) return;
    if (server.version === this.version) {
      this.renew(server);
      return;
    }
    const other = this.other();
    if (other) {
      if (server.version > other.version) this.other.set(server);
      return;
    }
    // Another part under the same version was saved: this text is what it was.
    if (server.text === this.base() && !this.autosave.running) {
      this.version = server.version;
      return;
    }
    // What is typed and not saved stays; its save is refused as stale and the person decides.
    if (this.pending || this.tooLong()) return;
    if (this.holding && server.text !== this.text().trim()) {
      this.other.set(server);
      return;
    }
    this.open(server);
  }

  /** Shows another draft of the same version while nobody types; whoever is in the text gets it when she leaves it. */
  private renew(server: SavedText): void {
    const same = (t: string) => t.replace(/\s+/g, ' ').trim();
    if (server.version !== this.version || this.pending || this.changed() || this.other()) return;
    if (same(server.text) === same(this.base())) this.late = undefined;
    else if (this.holding) this.late = server;
    else this.open(server);
  }

  /** The text an editor opens with: the saved one, or what Schulkern made and nobody has edited yet (version 0). */
  open(server: SavedText): void {
    this.late = undefined;
    this.version = server.version;
    this.base.set(server.text);
    this.text.set(server.text);
  }

  /** The typed text replaces what the other person saved. */
  keep(): void {
    const other = this.other();
    if (!other || this.tooLong()) return;
    this.version = other.version;
    this.base.set(other.text);
    this.other.set(undefined);
    this.autosave.touch();
  }

  /** The other person's text replaces the typed one. */
  take(): void {
    const other = this.other();
    if (!other) return;
    this.version = other.version;
    this.base.set(other.text);
    this.text.set(other.text);
    this.other.set(undefined);
  }
}
