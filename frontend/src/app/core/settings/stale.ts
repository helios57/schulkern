import { signal } from '@angular/core';
import { GrpcError, GrpcStatus } from 'nggorpc';
import type { I18nKey } from '../i18n/i18n';

/**
 * A refused save of a card that sends the state it was opened with (issue 364; REQ-CUST-GOV-024; UJ-17.E116 to E118):
 * somebody else saved since (ABORTED). The form stays as typed, `text` says why, and *Neuen Stand laden* (`reload`) drops the
 * entries only once the new state is there.
 */
export class StaleSave {
  readonly is = signal(false);
  private readonly failed = signal(false);

  /** The text at the button, null while no save was refused as stale. */
  text(): I18nKey | null {
    if (!this.is()) return null;
    return this.failed() ? 'settings.error.reload' : 'settings.error.stale';
  }

  /** Takes the refusal of a save; false when it is another one. */
  refused(error: unknown): boolean {
    this.failed.set(false);
    this.is.set(error instanceof GrpcError && error.code === GrpcStatus.ABORTED);
    return this.is();
  }

  clear(): void {
    this.is.set(false);
    this.failed.set(false);
  }

  /** Runs `load`, which puts the new state on the page; without an answer everything stays as it is. */
  async reload(load: () => Promise<void>): Promise<void> {
    try {
      await load();
      this.clear();
    } catch (error) {
      console.warn('the new state did not load', error);
      this.failed.set(true);
    }
  }
}
