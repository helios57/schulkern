import { signal } from '@angular/core';
import { GrpcError, GrpcStatus } from 'nggorpc';

/** The state of the status line of a field that saves as it is typed. */
export type SaveState = 'idle' | 'saving' | 'saved' | 'failed';

/**
 * Saves what is on the screen as it is typed (slice 2F.4; no timer): one save runs at a time, and a change made meanwhile asks for one
 * more that carries the latest text. A save that fails keeps what is typed (state *failed*, still `pending`): the next change or the
 * next load saves it again. Only a lock error (`locked`, a FAILED_PRECONDITION with that message) drops the typed text: `onLocked`
 * loads the server's state again.
 */
export class Autosave {
  readonly state = signal<SaveState>('idle');
  private saving = false;
  private again = false;
  private dirty = false;
  /** What the running save carries was given up. */
  private dropped = false;
  private changes = 0;
  private current: Promise<void> = Promise.resolve();

  constructor(
    private readonly save: () => Promise<void>,
    private readonly locked: readonly string[] = [],
    private readonly onLocked: () => Promise<void> = () => Promise.resolve(),
    /** Called whenever a flush ends and nothing is pending: the page decides from its own state whether to read again. */
    private readonly onIdle: () => void = () => undefined,
  ) {}

  /** Changed on the screen and not saved yet, or a save is running: the server's state never overwrites the screen. */
  get pending(): boolean {
    return this.dirty || this.saving;
  }

  /**
   * Moves with every change on the screen and every finished save: a load that began at another value holds an older state than the
   * screen and must not be filled in.
   */
  get version(): number {
    return this.changes;
  }

  /** A save is running now. */
  get running(): boolean {
    return this.saving;
  }

  /** The screen changed. */
  touch(): void {
    this.dirty = true;
    this.changes++;
    void this.flush();
  }

  /** Resolves when no save is running; whether everything is saved then says `pending`. */
  idle(): Promise<void> {
    return this.current;
  }

  /** Forgets what is typed and not saved, also when the save that is running fails. */
  drop(): void {
    this.dirty = false;
    this.again = false;
    this.dropped = this.saving;
    if (!this.saving) this.state.set('idle');
  }

  /** Saves what is on the screen; while a save runs, a change only asks for one more with the latest state. */
  flush(): Promise<void> {
    if (this.saving) {
      this.again = true;
      return this.current;
    }
    this.current = this.run();
    return this.current;
  }

  private async run(): Promise<void> {
    this.saving = true;
    try {
      do {
        this.again = false;
        this.dropped = false;
        this.state.set('saving');
        try {
          await this.save();
          this.changes++;
          if (!this.again) this.dirty = false;
          this.state.set('saved');
        } catch (e) {
          if (this.dropped) {
            this.state.set('idle');
            continue;
          }
          console.warn('the field did not save', e);
          this.state.set('failed');
          this.again = false;
          if (e instanceof GrpcError && e.code === GrpcStatus.FAILED_PRECONDITION && this.locked.includes(e.message)) {
            this.dirty = false;
            this.saving = false;
            this.state.set('idle');
            await this.onLocked();
          }
        }
      } while (this.again);
    } finally {
      this.saving = false;
    }
    if (!this.pending) this.onIdle();
  }
}
