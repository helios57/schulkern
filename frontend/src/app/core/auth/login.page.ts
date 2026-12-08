import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { Router, RouterLink } from '@angular/router';
import { Appearance } from '../appearance/appearance';
import { LanguageSwitch } from '../appearance/language-switch';
import { I18n, Locale } from '../i18n/i18n';
import { School } from '../school';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { AuthError, AuthService } from './auth.service';

type Problem = 'email' | 'server';

/** A plain address: something, an at sign, a domain with a dot. The server decides the rest. */
const ADDRESS = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;

/**
 * The login page (board Login): a person asks for a single-use sign-in link by email (UJ-01.S6). The
 * language switch changes every text at once and is kept on this device (UJ-01.S12); once signed in,
 * the person's own language applies.
 */
@Component({
  selector: 'sk-login-page',
  imports: [Button, Chip, Field, Icon, Input, LanguageSwitch, RouterLink],
  templateUrl: './login.page.html',
  host: { class: 'sk-login' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class LoginPage {
  protected readonly i18n = inject(I18n);
  protected readonly school = inject(School);
  private readonly auth = inject(AuthService);
  private readonly router = inject(Router);
  private readonly appearance = inject(Appearance);

  protected readonly email = signal('');
  protected readonly sending = signal(false);
  protected readonly problem = signal<Problem | null>(null);

  protected language(locale: Locale): Promise<void> {
    return this.appearance.choose({ locale });
  }

  protected async send(event: Event): Promise<void> {
    event.preventDefault();
    if (this.sending()) return;
    const address = this.email().trim();
    if (!ADDRESS.test(address)) {
      this.problem.set('email');
      return;
    }
    this.sending.set(true);
    this.problem.set(null);
    try {
      await this.auth.requestLink(address);
      await this.router.navigateByUrl('/login/sent');
    } catch (error) {
      this.problem.set(error instanceof AuthError && error.code === 'INVALID_EMAIL' ? 'email' : 'server');
    } finally {
      this.sending.set(false);
    }
  }
}
