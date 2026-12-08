import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { AccountServiceDefinition, GetSignInMethodsResponse } from '../../../gen/schulkern/account/v1/account';
import { Button } from '../../ui/button';
import { Card } from '../../ui/card';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { AuthService, PASSWORD_MAX, PASSWORD_MIN } from '../auth/auth.service';
import { zurichDay, zurichTime } from '../format/zurich-time';
import { I18n, I18nKey, Locale } from '../i18n/i18n';
import { SessionStore } from '../rpc/session.store';

/** Each language's name in its own language (the language switch's names). */
const LANGUAGE_NAMES: Readonly<Record<Locale, I18nKey>> = {
  'de-CH': 'shell.lang.name.de-CH',
  'fr-CH': 'shell.lang.name.fr-CH',
  'it-CH': 'shell.lang.name.it-CH',
  en: 'shell.lang.name.en',
};

type Problem = 'too_short' | 'too_long' | 'current_required' | 'wrong_current' | 'limited' | 'failed';

/**
 * Konto (board Account; slice 1C.1): the profile and the sign-in methods. The sign-in link is
 * always active; *Passwort* is set or changed here (UJ-11.S14): at least 12 characters, checked on
 * this page and again by the server, which saves nothing that breaks the rule (UJ-11.E11) and mails
 * the person about the new method. A demo session cannot set one: its persona is shared. Devices,
 * notifications and the second factor follow with slice 1C.3.
 */
@Component({
  selector: 'sk-account-page',
  imports: [Button, Card, Chip, Field, Icon, Input, RouterLink],
  templateUrl: './account.page.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class AccountPage {
  protected readonly i18n = inject(I18n);
  protected readonly session = inject(SessionStore);
  private readonly auth = inject(AuthService);
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();

  protected readonly min = PASSWORD_MIN;
  protected readonly max = PASSWORD_MAX;
  protected readonly methods = signal<GetSignInMethodsResponse | null>(null);
  protected readonly loadFailed = signal(false);
  /** Whether the password form is open. */
  protected readonly editing = signal(false);
  protected readonly password = signal('');
  /** The current password, asked when one exists (the server needs it unless the sign-in is recent). */
  protected readonly current = signal('');
  /** When a locked-out address may try again (HH:MM). */
  protected readonly freeAt = signal('');
  protected readonly busy = signal(false);
  protected readonly problem = signal<Problem | null>(null);
  protected readonly saved = signal(false);

  protected readonly name = computed(() => {
    const me = this.session.me();
    return me ? `${me.firstName} ${me.lastName}` : '';
  });
  protected readonly language = computed(() => this.i18n.t(LANGUAGE_NAMES[this.i18n.locale()]));
  protected readonly since = computed(() => {
    const at = this.methods()?.passwordSetAt;
    return at ? zurichDay(at.toISOString()) : '';
  });
  protected readonly error = computed(() => {
    switch (this.problem()) {
      case 'too_short':
        return this.i18n.t('account.signin.password.tooShort', { min: this.min });
      case 'too_long':
        return this.i18n.t('account.signin.password.tooLong', { max: this.max });
      default:
        return undefined;
    }
  });
  protected readonly currentError = computed(() => {
    switch (this.problem()) {
      case 'current_required':
        return this.i18n.t('account.signin.password.current.required');
      case 'wrong_current':
        return this.i18n.t('account.signin.password.current.wrong');
      case 'limited':
        return this.i18n.t('account.signin.password.current.locked', { time: this.freeAt() });
      default:
        return undefined;
    }
  });

  constructor() {
    void this.load();
  }

  private async load(): Promise<void> {
    try {
      this.methods.set(
        await firstValueFrom(
          this.transport.request(AccountServiceDefinition, AccountServiceDefinition.methods.getSignInMethods, {}),
        ),
      );
    } catch {
      this.loadFailed.set(true);
    }
  }

  protected open(): void {
    this.editing.set(true);
    this.saved.set(false);
    this.password.set('');
    this.current.set('');
    this.problem.set(null);
  }

  protected cancel(): void {
    this.editing.set(false);
    this.password.set('');
    this.current.set('');
    this.problem.set(null);
  }

  protected async save(event: Event): Promise<void> {
    event.preventDefault();
    if (this.busy()) return;
    const password = this.password();
    // Characters as the server counts them (code points, not UTF-16 units).
    const length = [...password].length;
    if (length < this.min) {
      this.problem.set('too_short');
      return;
    }
    if (length > this.max) {
      this.problem.set('too_long');
      return;
    }
    this.busy.set(true);
    this.problem.set(null);
    try {
      const answer = await this.auth.setPassword(password, this.current());
      if (typeof answer === 'object') {
        this.freeAt.set(answer.limited ? zurichTime(answer.limited) : '');
        this.problem.set('limited');
        return;
      }
      if (answer !== 'saved') {
        this.problem.set(answer);
        return;
      }
      this.editing.set(false);
      this.password.set('');
      this.current.set('');
      this.saved.set(true);
      await this.load();
    } catch {
      this.problem.set('failed');
    } finally {
      this.busy.set(false);
    }
  }
}
