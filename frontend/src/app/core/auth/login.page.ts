import { Location } from '@angular/common';
import { ChangeDetectionStrategy, Component, DestroyRef, DOCUMENT, inject, signal } from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { Appearance } from '../appearance/appearance';
import { LanguageSwitch } from '../appearance/language-switch';
import { zurichTime } from '../format/zurich-time';
import { I18n, Locale } from '../i18n/i18n';
import { NavigationNote } from '../navigation-note';
import { School } from '../school';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { KeptForOwner, PageOwner } from '../page-owner';
import { SchoolLogo } from '../school-logo';
import { SessionEnd } from '../session-end';
import { AuthError, Person, homeOf } from './auth.service';
import { Passkeys } from './passkeys';
import { SignIn } from './sign-in';

/** How long an offer of passkeys waits before a new one takes its place: a minute less than the server keeps it. */
const OFFER_MS = 4 * 60 * 1000;
/** After so many offers in a row that the browser ended by itself the page makes no other one. */
const MAX_CLOSED = 3;

type Problem = 'email' | 'server' | 'wrong' | 'limited' | 'passkey' | 'passkeyExpired';

/** A plain address: something, an at sign, a domain with a dot. The server decides the rest. */
const ADDRESS = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;

/**
 * The login page (board Login): a person asks for a single-use sign-in link by email (UJ-01.S6). The
 * language switch changes every text at once and is kept on this device (UJ-01.S12); once signed in,
 * the person's own language applies. *Mit Passwort anmelden* switches the form to the address and a
 * password (UJ-11.S14); a staff member is then asked for her second factor, as after a link. The
 * buttons of the providers the school offers lead to Google or Microsoft (UJ-01.S2, S7); an account
 * the school has not connected comes back with one generic answer (UJ-01.E1, E10). *Mit Passkey anmelden* asks the
 * device (UJ-11.S18); a browser that can also offers the passkeys in the list under the address field.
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
  private readonly signIn = inject(SignIn);
  private readonly navigation = inject(NavigationNote);
  private readonly appearance = inject(Appearance);
  protected readonly passkeys = inject(Passkeys);
  private readonly sessionEnd = inject(SessionEnd);
  private readonly owner = inject(PageOwner);
  private readonly location = inject(DOCUMENT).location;

  protected readonly email = signal('');
  protected readonly sending = signal(false);
  protected readonly problem = signal<Problem | null>(null);
  /** Entries made without a network still wait in this page, for the person who was signed in here (core/offline-vault). */
  protected readonly unsent = signal(this.sessionEnd.waiting());
  /** The server ended the session of this tab (signed out elsewhere, a lock, an exit): the page says so. */
  protected readonly ended = (inject(Location).getState() as { ended?: boolean } | null)?.ended === true;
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

  /** Ends the browser's waiting offer of passkeys: only one prompt can be open. */
  private waiting = new AbortController();
  /** How often in a row the browser ended an offer by itself. */
  private closed = 0;

  constructor() {
    inject(DestroyRef).onDestroy(() => this.waiting.abort());
    void this.offer();
  }

  /**
   * The passkeys in the list under the address field; picking one signs in, anything else changes nothing. An offer
   * is begun anew before its five minutes on the server are over, and after one that failed or was closed, so a page
   * that stays open always has one the server still knows.
   */
  private async offer(): Promise<void> {
    const round = (this.waiting = new AbortController());
    let renew = false;
    const timer = setTimeout(() => {
      renew = true;
      round.abort();
    }, OFFER_MS);
    try {
      if (!(await this.passkeys.conditional()) || round.signal.aborted) return;
      const answer = await this.passkeys.signIn(true, round.signal);
      if (answer.ok) return await this.enter(answer.person);
      if (answer.problem === 'cancelled') renew ||= !round.signal.aborted && ++this.closed <= MAX_CLOSED;
      else {
        this.refused(answer.problem);
        this.closed = 0;
        renew = !round.signal.aborted;
      }
    } catch {
      // The offer is an extra: the button and the other ways stay.
      return;
    } finally {
      clearTimeout(timer);
    }
    if (renew) void this.offer();
  }

  /** What the page says about a passkey that did not sign in. */
  private refused(problem: 'refused' | 'expired'): void {
    this.problem.set(problem === 'expired' ? 'passkeyExpired' : 'passkey');
  }

  protected async usePasskey(): Promise<void> {
    if (this.sending()) return;
    this.waiting.abort();
    this.sending.set(true);
    this.problem.set(null);
    try {
      const answer = await this.passkeys.signIn();
      if (answer.ok) return await this.enter(answer.person);
      if (answer.problem !== 'cancelled') this.refused(answer.problem);
    } catch (error) {
      // Somebody else signed in and left what waits here: she is signed out again, and the page says so already.
      if (!(error instanceof KeptForOwner)) this.problem.set('server');
    } finally {
      this.sending.set(false);
    }
    // The browser offers them again under the address field.
    void this.offer();
  }

  /** Gives the entries up that wait here: after a question, and then the page is loaded anew, on a shared tablet with its own view. */
  protected async discard(): Promise<void> {
    if (!(await this.sessionEnd.mayLose(this.owner.called))) return;
    await this.sessionEnd.end();
    this.location.assign('/');
  }

  private async enter(person: Person): Promise<void> {
    await this.navigation.goTo(homeOf(person), { replaceUrl: true });
  }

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
        await this.passwordSignIn(address);
      } else {
        await this.signIn.requestLink(address);
        await this.navigation.goTo('/login/sent');
      }
    } catch (error) {
      if (error instanceof KeptForOwner) return;
      this.problem.set(error instanceof AuthError && error.code === 'INVALID_EMAIL' ? 'email' : 'server');
    } finally {
      this.sending.set(false);
    }
  }

  private async passwordSignIn(address: string): Promise<void> {
    const answer = await this.signIn.signInWithPassword(address, this.password());
    if (answer.ok) {
      await this.enter(answer.person);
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
