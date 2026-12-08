import { ChangeDetectionStrategy, Component, computed, inject, input, signal } from '@angular/core';
import { AuthService } from '../auth/auth.service';
import { StepUpPrompt } from '../auth/step-up';
import { zurichTime } from '../format/zurich-time';
import { I18n } from '../i18n/i18n';
import { SessionStore } from '../rpc/session.store';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';

type Problem = { kind: 'wrong' } | { kind: 'limited'; time: string } | { kind: 'server' };

/**
 * The step-up prompt (board Totp, view "Step-up"; REQ-TECH-SEC-010; UJ-11.S2, S12, E12): opened in
 * place over the page when a sensitive action needs the second factor again. The code of the
 * authenticator app, or a recovery code, renews it for 10 minutes; then the action runs on without
 * the form being filled in again. A wrong code says so (UJ-01.E9); Abbrechen closes it, and the
 * action does not run.
 */
@Component({
  selector: 'sk-step-up-sheet',
  imports: [Button, Field, Icon, Input],
  templateUrl: './step-up.sheet.html',
  host: { class: 'sk-fb-layer' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class StepUpSheet {
  protected readonly i18n = inject(I18n);
  protected readonly session = inject(SessionStore);
  private readonly auth = inject(AuthService);

  readonly prompt = input.required<StepUpPrompt>();

  protected readonly recovery = signal(false);
  protected readonly code = signal('');
  protected readonly busy = signal(false);
  protected readonly done = signal(false);
  protected readonly problem = signal<Problem | null>(null);

  protected readonly error = computed(() => {
    const problem = this.problem();
    if (!problem) return undefined;
    if (problem.kind === 'wrong') return this.i18n.t('shell.stepUp.wrong');
    if (problem.kind === 'limited') return this.i18n.t('shell.stepUp.tooMany', { time: problem.time });
    return this.i18n.t('shell.stepUp.failed');
  });

  protected toggle(): void {
    this.recovery.update((on) => !on);
    this.code.set('');
    this.problem.set(null);
  }

  protected cancel(): void {
    this.prompt().cancelled();
  }

  protected async submit(event: Event): Promise<void> {
    event.preventDefault();
    if (this.busy() || this.done()) return;
    this.busy.set(true);
    this.problem.set(null);
    try {
      const answer = await this.auth.stepUp(this.code().trim(), this.recovery());
      if (answer.ok) {
        this.done.set(true);
        this.prompt().confirmed();
      } else if (answer.problem === 'limited') {
        this.problem.set({ kind: 'limited', time: zurichTime(answer.nextAt) });
      } else {
        this.problem.set({ kind: 'wrong' });
      }
    } catch {
      this.problem.set({ kind: 'server' });
    } finally {
      this.busy.set(false);
    }
  }
}
