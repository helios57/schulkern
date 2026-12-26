import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  Injector,
  afterNextRender,
  computed,
  inject,
  input,
  signal,
  viewChild,
} from '@angular/core';
import { AuthService } from '../auth/auth.service';
import { FactorWay, Way } from '../auth/factor-way';
import { Passkeys } from '../auth/passkeys';
import { StepUpPrompt } from '../auth/step-up';
import { zurichTime } from '../format/zurich-time';
import { I18n } from '../i18n/i18n';
import { cardTexts } from '../lazy-card';
import { SessionStore } from '../rpc/session.store';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { SignIn } from '../auth/sign-in';
import { stepUpDictionary } from './step-up.i18n';

type Problem =
  | { kind: 'wrong' }
  | { kind: 'passkey' }
  | { kind: 'expired' }
  | { kind: 'limited'; time: string }
  | { kind: 'server' };

/**
 * The step-up prompt (board Totp, view "Step-up"; REQ-TECH-SEC-010; UJ-11.S2, S12, E12): opened in
 * place over the page when a sensitive action needs the second factor again. The code of the
 * authenticator app, or a recovery code, renews it for 10 minutes; then the action runs on without
 * the form being filled in again; an account with a passkey may use it instead (UJ-11.S18). A wrong code says so (UJ-01.E9); Abbrechen closes it, and the
 * action does not run.
 */
@Component({
  selector: 'sk-step-up-sheet',
  imports: [Button, Field, Icon, Input],
  templateUrl: './step-up.sheet.html',
  host: { '[class.sk-fb-layer]': 'texts()' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class StepUpSheet {
  /** The prompt stands there with its texts, never without. */
  protected readonly texts = cardTexts(['stepUp', stepUpDictionary]);
  protected readonly i18n = inject(I18n);
  protected readonly session = inject(SessionStore);
  private readonly auth = inject(AuthService);
  private readonly signIn = inject(SignIn);

  readonly prompt = input.required<StepUpPrompt>();

  private readonly passkeys = inject(Passkeys);
  protected readonly by = new FactorWay(
    computed(() => this.auth.person()?.factors ?? []),
    this.passkeys.supported,
  );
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
    if (problem.kind === 'wrong') return this.i18n.t('stepUp.wrong');
    if (problem.kind === 'passkey') return this.i18n.t('stepUp.passkey.wrong');
    if (problem.kind === 'expired') return this.i18n.t('stepUp.passkey.expired');
    if (problem.kind === 'limited') return this.i18n.t('stepUp.tooMany', { time: problem.time });
    return this.i18n.t('stepUp.failed');
  });

  /** Another way: the focus goes to what it asks for, the field or the button of the device's prompt. */
  protected pick(way: Way): void {
    this.by.pick(way);
    this.code.set('');
    this.problem.set(null);
    afterNextRender(() => this.entry()?.nativeElement.focus(), { injector: this.injector });
  }

  protected cancel(): void {
    this.prompt().cancelled();
  }

  protected async usePasskey(): Promise<void> {
    if (this.busy() || this.done()) return;
    this.busy.set(true);
    this.problem.set(null);
    try {
      const answer = await this.passkeys.verify();
      if (answer.ok) {
        this.done.set(true);
        this.prompt().confirmed();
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
      const answer = await this.signIn.stepUp(this.code().trim(), this.recovery());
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
