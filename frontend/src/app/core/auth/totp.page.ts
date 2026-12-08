import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { Router } from '@angular/router';
import { zurichTime } from '../format/zurich-time';
import { I18n } from '../i18n/i18n';
import { School } from '../school';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { AuthService } from './auth.service';

type Problem = { kind: 'wrong' } | { kind: 'limited'; time: string } | { kind: 'server' };

/**
 * The code prompt of a staff session after the sign-in link (board Totp, "Abfrage" and "Fehler"):
 * the code of the authenticator app (UJ-01.S9), or one of the recovery codes (UJ-01.S10). A wrong
 * or used code says so and signs nobody in (UJ-01.E9).
 */
@Component({
  selector: 'sk-totp-page',
  imports: [Button, Field, Icon, Input],
  templateUrl: './totp.page.html',
  host: { class: 'sk-auth sk-auth--tight' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class TotpPage {
  protected readonly i18n = inject(I18n);
  protected readonly auth = inject(AuthService);
  protected readonly school = inject(School);
  private readonly router = inject(Router);

  /** Whether a recovery code is entered instead of the app's code. */
  protected readonly recovery = signal(false);
  protected readonly code = signal('');
  protected readonly busy = signal(false);
  protected readonly done = signal(false);
  protected readonly problem = signal<Problem | null>(null);

  protected readonly error = computed(() => {
    const problem = this.problem();
    if (!problem) return undefined;
    if (problem.kind === 'wrong')
      return this.i18n.t(this.recovery() ? 'auth.totp.recovery.wrong' : 'auth.totp.code.wrong');
    if (problem.kind === 'limited') return this.i18n.t('auth.totp.tooMany', { time: problem.time });
    return this.i18n.t('auth.failed');
  });

  protected toggle(): void {
    this.recovery.update((on) => !on);
    this.code.set('');
    this.problem.set(null);
  }

  protected async submit(event: Event): Promise<void> {
    event.preventDefault();
    if (this.busy() || this.done()) return;
    this.busy.set(true);
    this.problem.set(null);
    try {
      const answer = await this.auth.verifyCode(this.code().trim(), this.recovery());
      if (answer.ok) {
        this.done.set(true);
        await this.router.navigateByUrl('/', { replaceUrl: true });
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
