import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { Appearance } from '../appearance/appearance';
import { LanguageSwitch } from '../appearance/language-switch';
import { zurichTime } from '../format/zurich-time';
import { I18n, Locale } from '../i18n/i18n';
import { School } from '../school';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { SchoolLogo } from '../school-logo';
import { AuthError, AuthService, homeOf } from './auth.service';

type Problem = 'email' | 'server' | 'wrong' | 'limited';

/** A plain address: something, an at sign, a domain with a dot. The server decides the rest. */
const ADDRESS = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;

/**
 * The login page (board Login): a person asks for a single-use sign-in link by email (UJ-01.S6). The
 * language switch changes every text at once and is kept on this device (UJ-01.S12); once signed in,
 * the person's own language applies. *Mit Passwort anmelden* switches the form to the address and a
 * password (UJ-11.S14); a staff member is then asked for her second factor, as after a link. The
 * buttons of the providers the school offers lead to Google or Microsoft (UJ-01.S2, S7); an account
 * the school has not connected comes back with one generic answer (UJ-01.E1, E10).
 */
@Component({
  selector: 'sk-login-page',
  imports: [Button, Chip, Field, Icon, Input, LanguageSwitch, RouterLink, SchoolLogo],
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
  /** Whether the form signs in with a password instead of asking for a link. */
  protected readonly withPassword = signal(false);
  protected readonly password = signal('');
  /** When a locked-out address may try a password again (HH:MM). */
  protected readonly freeAt = signal('');
  /**
   * The answer of a sign-in with Google or Microsoft that did not go through (the server sends the
   * browser back to /login?oauth=…, slice 1C.4): "not_invited" (one answer for every account the
   * school has not connected) or "failed".
   */
  protected readonly oauthProblem = signal<'not_invited' | 'failed' | null>(oauthAnswer(inject(ActivatedRoute)));

  protected language(locale: Locale): Promise<void> {
    return this.appearance.choose({ locale });
  }

  protected usePassword(on: boolean): void {
    this.withPassword.set(on);
    this.password.set('');
    this.problem.set(null);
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
      if (this.withPassword()) {
        await this.signIn(address);
      } else {
        await this.auth.requestLink(address);
        await this.router.navigateByUrl('/login/sent');
      }
    } catch (error) {
      this.problem.set(error instanceof AuthError && error.code === 'INVALID_EMAIL' ? 'email' : 'server');
    } finally {
      this.sending.set(false);
    }
  }

  private async signIn(address: string): Promise<void> {
    const answer = await this.auth.signInWithPassword(address, this.password());
    if (answer.ok) {
      await this.router.navigateByUrl(homeOf(answer.person), { replaceUrl: true });
      return;
    }
    if (answer.problem === 'limited') this.freeAt.set(answer.nextAt ? zurichTime(answer.nextAt) : '');
    this.problem.set(answer.problem);
  }
}

/** The ?oauth= answer of the address the page was opened with. */
function oauthAnswer(route: ActivatedRoute): 'not_invited' | 'failed' | null {
  const answer = route.snapshot.queryParamMap.get('oauth');
  if (answer === 'not_invited' || answer === 'failed') return answer;
  return null;
}
