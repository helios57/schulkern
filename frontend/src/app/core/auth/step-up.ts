import { Injectable, inject, signal } from '@angular/core';
import { GrpcError, GrpcStatus } from 'nggorpc';
import type { I18nKey } from '../i18n/i18n';
import { SessionEnd } from '../session-end';
import { AuthError } from './auth.service';

/** The message of the server's answer to a sensitive action whose second factor is too old. */
export const STEP_UP_REQUIRED = 'STEP_UP_REQUIRED';

/** The person closed the step-up prompt with Abbrechen: the action did not run (UJ-11.E12). */
export class StepUpCancelled extends Error {
  override readonly name = 'StepUpCancelled';
}

/** Whether an RPC (or a request under /auth/) failed because the action needs the second factor again. */
export function needsStepUp(error: unknown): boolean {
  return (
    (error instanceof GrpcError &&
      error.code === GrpcStatus.FAILED_PRECONDITION &&
      error.message === STEP_UP_REQUIRED) ||
    (error instanceof AuthError && error.code === 'STEP_UP_REQUIRED')
  );
}

/** The open prompt: the action it confirms, and how the prompt ends. */
export interface StepUpPrompt {
  action: I18nKey;
  confirmed: () => void;
  cancelled: () => void;
}

/**
 * The step-up of sensitive actions (REQ-TECH-SEC-010, FRONTEND-AND-UX §2, board Totp "Step-up"):
 * run() sends a command; when the server answers STEP_UP_REQUIRED, the shell opens the prompt
 * *Bestätige, dass du es bist* in place, and after the code the very same command is sent again,
 * with the same idempotency key, so no form is filled in twice (UJ-11.S2). Abbrechen rejects with
 * StepUpCancelled and the form keeps its input (UJ-11.E12).
 */
@Injectable({ providedIn: 'root' })
export class StepUp {
  /** The prompt the shell shows; null while none is open. */
  readonly prompt = signal<StepUpPrompt | null>(null);
  /** Moves when a session ends: an answer that comes later belongs to nobody. */
  private session = 0;

  constructor() {
    inject(SessionEnd).onEnd(() => this.end());
  }

  /** The session ended: the open prompt closes, and the command behind it is never sent. */
  end(): void {
    this.session++;
    this.prompt()?.cancelled();
  }

  /** Runs the command; asks for the second factor and runs it once more when the server wants it. */
  async run<T>(command: () => Promise<T>, action: I18nKey): Promise<T> {
    const session = this.session;
    try {
      return await command();
    } catch (error) {
      if (!needsStepUp(error)) throw error;
    }
    if (session !== this.session) throw new StepUpCancelled();
    await this.ask(action);
    return command();
  }

  private ask(action: I18nKey): Promise<void> {
    return new Promise<void>((resolve, reject) => {
      this.prompt()?.cancelled();
      // A late answer to a prompt that is closed closes no other one.
      const close = () => {
        if (this.prompt() === prompt) this.prompt.set(null);
      };
      const prompt: StepUpPrompt = {
        action,
        confirmed: () => {
          close();
          resolve();
        },
        cancelled: () => {
          close();
          reject(new StepUpCancelled());
        },
      };
      this.prompt.set(prompt);
    });
  }
}
