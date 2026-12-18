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
  private changes = 0;
  private reloadWanted = false;

  constructor(
    private readonly save: () => Promise<void>,
    private readonly locked: readonly string[] = [],
    private readonly onLocked: () => Promise<void> = () => Promise.resolve(),
    private readonly reload: () => void = () => undefined,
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

  /**
   * A load was dropped because it began before a change or a save: it may hold another person's newer change, so the page loads
   * again as soon as nothing is typed or in flight (at once, or when the running save has finished).
   */
  wantReload(): void {
    this.reloadWanted = true;
    this.reloadIfIdle();
  }

  private reloadIfIdle(): void {
    if (!this.reloadWanted || this.pending) return;
    this.reloadWanted = false;
    this.reload();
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

  /** Saves what is on the screen; while a save runs, a change only asks for one more with the latest state. */
  async flush(): Promise<void> {
    if (this.saving) {
      this.again = true;
      return;
    }
    this.saving = true;
    try {
      do {
        this.again = false;
        this.state.set('saving');
        try {
          await this.save();
          this.changes++;
          if (!this.again) this.dirty = false;
          this.state.set('saved');
        } catch (e) {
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
    this.reloadIfIdle();
    if (!this.pending) this.onIdle();
  }
}
