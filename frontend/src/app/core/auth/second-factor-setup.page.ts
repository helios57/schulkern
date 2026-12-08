import { ChangeDetectionStrategy, Component, OnInit, inject, signal } from '@angular/core';
import { ActivatedRoute, Router } from '@angular/router';
import { zurichTime } from '../format/zurich-time';
import { I18n } from '../i18n/i18n';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { AuthService, TotpSetup } from './auth.service';

type State = 'loading' | 'setup' | 'codes' | 'failed';
type Problem = { kind: 'wrong' } | { kind: 'limited'; time: string } | { kind: 'server' };

/**
 * The set-up of the second factor (board Totp, "Einrichten"): the only page a staff session reaches
 * before it has one (UJ-01.S3). The QR code is an image the server renders from the otpauth
 * address; the same secret is shown for typing by hand. The first right code activates the factor,
 * and the 10 recovery codes are shown this one time (UJ-01.S8).
 */
@Component({
  selector: 'sk-second-factor-setup-page',
  imports: [Button, Field, Icon, Input],
  templateUrl: './second-factor-setup.page.html',
  host: { class: 'sk-auth sk-auth--tight' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SecondFactorSetupPage implements OnInit {
  protected readonly i18n = inject(I18n);
  protected readonly auth = inject(AuthService);
  private readonly router = inject(Router);
  /** Where the page goes after the codes: the start page, or the account page of a guardian (route data done). */
  private readonly done: string = inject(ActivatedRoute).snapshot.data['done'] ?? '/';
  /** A guardian or student sets it up by choice (UJ-11.S12); for staff it is mandatory. */
  protected readonly optional = this.done !== '/';

  protected readonly state = signal<State>('loading');
  protected readonly setup = signal<TotpSetup | null>(null);
  protected readonly code = signal('');
  protected readonly busy = signal(false);
  protected readonly problem = signal<Problem | null>(null);
  protected readonly copied = signal(false);
  protected readonly recoveryCodes = signal<string[]>([]);

  ngOnInit(): void {
    void this.load();
  }

  private async load(): Promise<void> {
    try {
      this.setup.set(await this.auth.startTotpSetup());
      this.state.set('setup');
    } catch {
      this.state.set('failed');
    }
  }

  protected async copy(): Promise<void> {
    const secret = this.setup()?.secret;
    if (!secret) return;
    try {
      await navigator.clipboard.writeText(secret.replaceAll(' ', ''));
      this.copied.set(true);
    } catch {
      // Without the clipboard the key is still there to read.
    }
  }

  protected async activate(event: Event): Promise<void> {
    event.preventDefault();
    if (this.busy()) return;
    this.busy.set(true);
    this.problem.set(null);
    try {
      const answer = await this.auth.activateTotp(this.code().trim());
      if (answer.ok) {
        this.recoveryCodes.set(answer.value);
        this.state.set('codes');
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

  protected async continue(): Promise<void> {
    await this.router.navigateByUrl(this.done, { replaceUrl: true });
  }

  protected error(): string | undefined {
    const problem = this.problem();
    if (!problem) return undefined;
    if (problem.kind === 'wrong') return this.i18n.t('auth.totp.code.wrong');
    if (problem.kind === 'limited') return this.i18n.t('auth.totp.tooMany', { time: problem.time });
    return this.i18n.t('auth.failed');
  }
}
