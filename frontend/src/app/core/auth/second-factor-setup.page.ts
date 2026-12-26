import { ChangeDetectionStrategy, Component, OnInit, inject, signal } from '@angular/core';
import { ActivatedRoute } from '@angular/router';
import { zurichTime } from '../format/zurich-time';
import { I18n } from '../i18n/i18n';
import { KEEPS_PART, NavigationNote } from '../navigation-note';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { AuthService } from './auth.service';
import { PasskeySetup } from './passkey-setup';
import { Passkeys } from './passkeys';
import { RecoveryCodes } from './recovery-codes';
import { SignIn, TotpSetup } from './sign-in';
import { StepUp, StepUpCancelled } from './step-up';

type State = 'loading' | 'presence' | 'setup' | 'passkey' | 'codes' | 'failed';
type Problem = { kind: 'wrong' } | { kind: 'wrongPassword' } | { kind: 'limited'; time: string } | { kind: 'server' };

/**
 * The set-up of the second factor (board Totp, "Einrichten"): the only page a staff session reaches
 * before it has one (UJ-01.S3). The QR code is an image the server renders from the otpauth
 * address; the same secret is shown for typing by hand. The first right code activates the factor,
 * and the 10 recovery codes are shown this one time (UJ-01.S8). A staff member may set up a passkey
 * instead (*Lieber einen Passkey einrichten*, UJ-11.S18); one whose factor is a passkey adds the app
 * from *Konto* and confirms with the passkey first.
 */
@Component({
  selector: 'sk-second-factor-setup-page',
  imports: [Button, Field, Icon, Input, PasskeySetup, RecoveryCodes],
  templateUrl: './second-factor-setup.page.html',
  host: { class: 'sk-auth sk-auth--tight' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SecondFactorSetupPage implements OnInit {
  protected readonly i18n = inject(I18n);
  protected readonly auth = inject(AuthService);
  private readonly signIn = inject(SignIn);
  protected readonly passkeys = inject(Passkeys);
  private readonly stepUp = inject(StepUp);
  private readonly navigation = inject(NavigationNote);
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
  /** The current password of a full session older than 10 minutes (UJ-11.S12); kept for the activation. */
  protected readonly password = signal('');
  protected readonly current = signal('');
  /** The QR code is shown only to a session that needs no proof: an older one types the key. */
  protected readonly showQr = signal(true);
  protected readonly recoveryCodes = signal<string[]>([]);

  ngOnInit(): void {
    void this.load();
  }

  protected async load(): Promise<void> {
    this.problem.set(null);
    try {
      const answer = await this.stepUp.run(() => this.signIn.startTotpSetup(this.current()), 'stepUp.action.factor');
      if (answer.ok) {
        this.setup.set(answer.setup);
        this.showQr.set(this.current() === '');
        this.state.set('setup');
      } else {
        this.refused(answer);
      }
    } catch (error) {
      // She closed the step-up prompt, or it did not come: nothing was set up, back to where she came from, with the message why.
      if (error instanceof StepUpCancelled) {
        await this.navigation.goTo(this.done, { replaceUrl: true, info: KEEPS_PART });
        return;
      }
      this.state.set('failed');
    }
  }

  /** What a step that proves presence answers when it does not go through. */
  private refused(answer: { problem: string; nextAt?: string }): void {
    if (answer.problem === 'presence') {
      // The session is older than 10 minutes: the current password first. Without it a wrong one is told.
      this.current.set('');
      this.state.set('presence');
    } else if (answer.problem === 'wrong_password') {
      this.current.set('');
      this.problem.set({ kind: 'wrongPassword' });
      this.state.set('presence');
    } else if (answer.problem === 'limited') {
      this.problem.set({ kind: 'limited', time: zurichTime(answer.nextAt ?? '') });
    } else {
      this.problem.set({ kind: 'wrong' });
    }
  }

  /** The current password of an older session: begins the set-up, or goes on with the code already typed. */
  protected async prove(event: Event): Promise<void> {
    event.preventDefault();
    if (this.busy() || this.password().trim() === '') return;
    this.busy.set(true);
    this.current.set(this.password());
    this.password.set('');
    try {
      await this.load();
    } finally {
      this.busy.set(false);
    }
  }

  /** Neu anmelden: an account without a password proves it is her with a new sign-in link. */
  protected async signInAgain(): Promise<void> {
    await this.auth.signOut();
    await this.navigation.goTo('/login', { replaceUrl: true });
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
      const answer = await this.stepUp.run(
        () => this.signIn.activateTotp(this.code().trim(), this.current()),
        'stepUp.action.factor',
      );
      if (answer.ok) {
        this.recoveryCodes.set(answer.value);
        this.current.set('');
        this.state.set('codes');
      } else {
        this.refused(answer);
      }
    } catch (error) {
      if (!(error instanceof StepUpCancelled)) this.problem.set({ kind: 'server' });
    } finally {
      this.busy.set(false);
    }
  }

  /** The passkey is stored: with it come the recovery codes. */
  protected stored(codes: string[]): void {
    this.recoveryCodes.set(codes);
    this.state.set('codes');
  }

  protected async continue(): Promise<void> {
    await this.navigation.goTo(this.done, { replaceUrl: true });
  }

  protected error(): string | undefined {
    const problem = this.problem();
    if (!problem) return undefined;
    if (problem.kind === 'wrong') return this.i18n.t('auth.totp.code.wrong');
    if (problem.kind === 'wrongPassword') return this.i18n.t('auth.setup.presence.wrong');
    if (problem.kind === 'limited') return this.i18n.t('auth.totp.tooMany', { time: problem.time });
    return this.i18n.t('auth.failed');
  }
}
