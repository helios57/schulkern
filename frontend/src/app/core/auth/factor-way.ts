import { Signal, computed, signal } from '@angular/core';
import { Factor } from './auth.service';

/** How a second factor is entered: the app's code, a recovery code, or a passkey. */
export type Way = 'code' | 'recovery' | 'passkey';

/**
 * The ways of the code prompt and the step-up (board Totp): the page starts with the authenticator app, or with
 * the passkey of an account that has no app, and offers the others below. Without a passkey the browser can use,
 * an account without the app has its recovery codes.
 */
export class FactorWay {
  private readonly picked = signal<Way | null>(null);
  readonly hasApp = computed(() => this.factors().includes('TOTP') || !this.factors().includes('PASSKEY'));
  readonly hasPasskey = computed(() => this.supported && this.factors().includes('PASSKEY'));
  readonly way = computed<Way>(
    () => this.picked() ?? (this.hasApp() ? 'code' : this.hasPasskey() ? 'passkey' : 'recovery'),
  );

  constructor(
    private readonly factors: Signal<readonly Factor[]>,
    private readonly supported: boolean,
  ) {}

  pick(way: Way): void {
    this.picked.set(way);
  }
}
