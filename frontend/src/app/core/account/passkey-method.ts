import { ChangeDetectionStrategy, Component, inject, input, output, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { Passkey } from '../../../gen/schulkern/account/v1/account';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { AuthService } from '../auth/auth.service';
import { Passkeys } from '../auth/passkeys';
import { StepUp, StepUpCancelled } from '../auth/step-up';
import { zurichDay } from '../format/zurich-time';
import { I18n } from '../i18n/i18n';
import { NavigationNote } from '../navigation-note';
import { AccountApi } from './account.api';

/** The longest name of a passkey, in characters (auth.PasskeyLabelMax on the server). */
const LABEL_MAX = 60;

type Problem = 'known' | 'too_many' | 'expired' | 'sign_in_again' | 'last_factor' | 'failed';

/**
 * The passkeys of *Anmeldung* on the account page (board Account, *Passkey*; slice 5C.1; UJ-11.S18, E5): adding one
 * with a name of its own, the list with the day of each, and *Entfernen* after a confirmation that names what is
 * left. A device that does not check its person stores nothing and is offered the authenticator app instead.
 */
@Component({
  selector: 'sk-passkey-method',
  imports: [Button, Chip, Field, Icon, Input, RouterLink],
  templateUrl: './passkey-method.html',
  host: { class: 'sk-vstack sk-grow sk-min0' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PasskeyMethod {
  protected readonly i18n = inject(I18n);
  private readonly browser = inject(Passkeys);
  private readonly api = inject(AccountApi);
  private readonly auth = inject(AuthService);
  private readonly stepUp = inject(StepUp);
  private readonly navigation = inject(NavigationNote);

  readonly passkeys = input.required<Passkey[]>();
  /** The name offered for a new one: the device and whose it is. */
  readonly suggestion = input('');
  /** Whether the account has the authenticator app already (then it is not offered). */
  readonly hasApp = input(false);
  /** A demo session shares its persona's account: it adds and removes nothing. */
  readonly demo = input(false);
  /** The list has changed on the server. */
  readonly changed = output<void>();

  protected readonly supported = this.browser.supported;
  protected readonly max = LABEL_MAX;
  /** What is open: the name of a new passkey, the refusal of the device, or the passkey about to go. */
  protected readonly open = signal<'name' | 'refused' | Passkey | null>(null);
  protected readonly label = signal('');
  protected readonly labelMissing = signal(false);
  protected readonly busy = signal(false);
  protected readonly problem = signal<Problem | null>(null);
  protected readonly note = signal<'saved' | 'removed' | null>(null);

  protected removing(): Passkey | null {
    const open = this.open();
    return open !== null && typeof open === 'object' ? open : null;
  }

  protected since(key: Passkey): string {
    return key.createdAt ? zurichDay(key.createdAt.toISOString()) : '';
  }

  protected start(): void {
    if (this.open() !== 'refused') this.label.set(this.suggestion());
    this.reset('name');
  }

  protected close(): void {
    this.reset(null);
  }

  protected ask(key: Passkey): void {
    this.reset(key);
  }

  private reset(open: 'name' | 'refused' | Passkey | null): void {
    this.open.set(open);
    this.labelMissing.set(false);
    this.problem.set(null);
    this.note.set(null);
  }

  /** Neu anmelden: only a new sign-in proves that it is she. */
  protected async signInAgain(): Promise<void> {
    await this.auth.signOut();
    await this.navigation.goTo('/login', { replaceUrl: true });
  }

  protected async save(event: Event): Promise<void> {
    event.preventDefault();
    if (this.busy()) return;
    const label = this.label().trim();
    if (label === '' || [...label].length > LABEL_MAX) {
      this.labelMissing.set(true);
      return;
    }
    await this.act(async () => {
      const answer = await this.stepUp.run(() => this.browser.add(label), 'shell.stepUp.action.passkeyAdd');
      if (answer.ok) {
        this.reset(null);
        this.note.set('saved');
        this.changed.emit();
      } else if (answer.problem === 'unverified') {
        this.reset('refused');
      } else {
        this.problem.set(answer.problem);
      }
    });
  }

  protected async remove(key: Passkey): Promise<void> {
    await this.act(async () => {
      await this.api.removePasskey(key.id);
      this.reset(null);
      this.note.set('removed');
      this.changed.emit();
    });
  }

  private async act(run: () => Promise<void>): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.labelMissing.set(false);
    this.problem.set(null);
    try {
      await run();
    } catch (error) {
      if (!(error instanceof StepUpCancelled)) this.problem.set(problemOf(error));
    } finally {
      this.busy.set(false);
    }
  }
}

function problemOf(error: unknown): Problem {
  if (error instanceof GrpcError && error.code === GrpcStatus.FAILED_PRECONDITION) {
    if (error.message === 'SIGN_IN_AGAIN') return 'sign_in_again';
    if (error.message === 'last_factor') return 'last_factor';
  }
  console.warn('the passkey command failed', error);
  return 'failed';
}
