import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  Injector,
  afterNextRender,
  computed,
  inject,
  signal,
  viewChild,
} from '@angular/core';
import { zurichTime } from '../format/zurich-time';
import { I18n } from '../i18n/i18n';
import { NavigationNote } from '../navigation-note';
import { School } from '../school';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { AuthService } from './auth.service';
import { FactorWay, Way } from './factor-way';
import { Passkeys } from './passkeys';
import { SignIn } from './sign-in';

type Problem =
  | { kind: 'wrong' }
  | { kind: 'passkey' }
  | { kind: 'expired' }
  | { kind: 'limited'; time: string }
  | { kind: 'server' };

/**
 * The code prompt of a staff session after the sign-in link (board Totp, "Abfrage" and "Fehler"):
 * the code of the authenticator app (UJ-01.S9), or one of the recovery codes (UJ-01.S10). A wrong
 * or used code says so and signs nobody in (UJ-01.E9). An account with a passkey confirms with it instead of the
 * code (*Passkey statt Code*, UJ-11.S18).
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
  private readonly signIn = inject(SignIn);
  protected readonly school = inject(School);
  protected readonly navigation = inject(NavigationNote);

  private readonly passkeys = inject(Passkeys);

  /** The app's code, a recovery code or a passkey. */
  protected readonly by = new FactorWay(
    computed(() => this.auth.person()?.factors ?? []),
    this.passkeys.supported,
  );
  /** Whether a recovery code is entered instead of the app's code. */
  protected readonly recovery = computed(() => this.by.way() === 'recovery');
  protected readonly code = signal('');
  private readonly entry = viewChild('entry', { read: ElementRef<HTMLElement> });
  private readonly injector = inject(Injector);
  protected readonly busy = signal(false);
  protected readonly done = signal(false);
  protected readonly problem = signal<Problem | null>(null);

  protected readonly error = computed(() => {
    const problem = this.problem();
    if (!problem) return undefined;
    if (problem.kind === 'wrong')
      return this.i18n.t(this.recovery() ? 'auth.totp.recovery.wrong' : 'auth.totp.code.wrong');
    if (problem.kind === 'passkey') return this.i18n.t('auth.totp.passkey.wrong');
    if (problem.kind === 'expired') return this.i18n.t('auth.passkey.expired');
    if (problem.kind === 'limited') return this.i18n.t('auth.totp.tooMany', { time: problem.time });
    return this.i18n.t('auth.failed');
  });

  /** Another way: the focus goes to what it asks for, the field or the button of the device's prompt. */
  protected pick(way: Way): void {
    this.by.pick(way);
    this.code.set('');
    this.problem.set(null);
    afterNextRender(() => this.entry()?.nativeElement.focus(), { injector: this.injector });
  }

  protected async usePasskey(): Promise<void> {
    if (this.busy() || this.done()) return;
    this.busy.set(true);
    this.problem.set(null);
    try {
      const answer = await this.passkeys.verify();
      if (answer.ok) {
        this.done.set(true);
        await this.navigation.goTo('/', { replaceUrl: true });
      } else if (answer.problem !== 'cancelled') {
        this.problem.set({ kind: answer.problem === 'expired' ? 'expired' : 'passkey' });
      }
    } catch {
      this.problem.set({ kind: 'server' });
    } finally {
      this.busy.set(false);
    }
  }

  protected async submit(event: Event): Promise<void> {
    event.preventDefault();
    if (this.busy() || this.done()) return;
    this.busy.set(true);
    this.problem.set(null);
    try {
      const answer = await this.signIn.verifyCode(this.code().trim(), this.recovery());
      if (answer.ok) {
        this.done.set(true);
        await this.navigation.goTo('/', { replaceUrl: true });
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
