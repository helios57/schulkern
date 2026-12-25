import { ChangeDetectionStrategy, Component, DOCUMENT, computed, inject, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { Appearance } from '../appearance/appearance';
import { LanguageSwitch } from '../appearance/language-switch';
import { zurichDay } from '../format/zurich-time';
import { I18n, I18nKey, LOCALES, Locale } from '../i18n/i18n';
import { NavigationNote } from '../navigation-note';
import { School } from '../school';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { SchoolLogo } from '../school-logo';
import { Field, Input } from '../../ui/field';
import { AuthService, Person, homeOf } from './auth.service';
import { PasskeySetup } from './passkey-setup';
import { Passkeys } from './passkeys';
import { RecoveryCodes } from './recovery-codes';
import { Invitation, PASSWORD_MAX, PASSWORD_MIN, SignIn, SignInMethod } from './sign-in';

type State = 'checking' | 'invite' | 'accepted' | 'password' | 'passkey' | 'codes' | 'expired' | 'failed';

/** The role names of the invitation page, in the order a person with several is named by. */
const ROLE_ORDER = [
  'SCHOOL_ADMIN',
  'SECRETARY',
  'TEACHER',
  'FINANCE_ADMIN',
  'DPO_AUDITOR',
  'KITCHEN_STAFF',
  'CARE_STAFF',
  'BUS_DRIVER',
  'STUDENT_OS',
  'GUARDIAN',
] as const;

/** Each method's title, line, button and hint on step 2. */
const METHODS: Readonly<Record<SignInMethod, { title: I18nKey; meta: I18nKey; finish: I18nKey; hint: I18nKey }>> = {
  LINK: {
    title: 'auth.invite.method.link',
    meta: 'auth.invite.method.link.meta',
    finish: 'auth.invite.finish.link',
    hint: 'auth.invite.finish.link.hint',
  },
  GOOGLE: {
    title: 'auth.invite.method.google',
    meta: 'auth.invite.method.google.meta',
    finish: 'auth.invite.finish.google',
    hint: 'auth.invite.finish.provider.hint',
  },
  MICROSOFT: {
    title: 'auth.invite.method.microsoft',
    meta: 'auth.invite.method.microsoft.meta',
    finish: 'auth.invite.finish.microsoft',
    hint: 'auth.invite.finish.provider.hint',
  },
  PASSKEY: {
    title: 'auth.invite.method.passkey',
    meta: 'auth.invite.method.passkey.meta',
    finish: 'auth.invite.finish.passkey',
    hint: 'auth.invite.finish.passkey.hint',
  },
  PASSWORD: {
    title: 'auth.invite.method.password',
    meta: 'auth.invite.method.password.meta',
    finish: 'auth.invite.finish.password',
    hint: 'auth.invite.finish.password.hint',
  },
};

/** The language names of the help line, in the language shown. */
const LANGUAGE_KEYS: Readonly<Record<Locale, I18nKey>> = {
  'de-CH': 'auth.invite.language.de-CH',
  'fr-CH': 'auth.invite.language.fr-CH',
  'it-CH': 'auth.invite.language.it-CH',
  en: 'auth.invite.language.en',
};

/**
 * The page an invitation link opens (board Invite; UJ-01.S1, S5, E8). The token is the fragment of
 * the address, which a mail scanner's request never carries. Step 1 shows who invites whom, for
 * which children or class, until when, and the language, which opens as the one the school has
 * for the person and switches at once; only the click "Einladung annehmen" redeems the invitation,
 * stores the language and signs in this device. Step 2 offers the sign-in methods for next time;
 * *Passwort* (slice 1C.1) leads to a last step that sets it (at least 12 characters, UJ-11.S14), *Passkey*
 * (slice 5C.1, UJ-11.S18) to one that names it; for staff it is the second factor too, with its recovery codes.
 * An unknown, used, replaced or expired invitation shows one generic state without account data.
 */
@Component({
  selector: 'sk-invite-page',
  imports: [Button, Chip, Field, Icon, Input, LanguageSwitch, PasskeySetup, RecoveryCodes, RouterLink, SchoolLogo],
  templateUrl: './invite.page.html',
  host: { class: 'sk-auth sk-auth--tight' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class InvitePage {
  protected readonly i18n = inject(I18n);
  protected readonly school = inject(School);
  private readonly auth = inject(AuthService);
  private readonly signIn = inject(SignIn);
  private readonly navigation = inject(NavigationNote);
  private readonly appearance = inject(Appearance);
  private readonly document = inject(DOCUMENT);
  private readonly passkeys = inject(Passkeys);
  private token = '';

  protected readonly state = signal<State>('checking');
  protected readonly invitation = signal<Invitation | null>(null);
  protected readonly busy = signal(false);
  protected readonly method = signal<SignInMethod>('LINK');
  private person: Person | null = null;
  protected readonly min = PASSWORD_MIN;
  protected readonly max = PASSWORD_MAX;
  protected readonly password = signal('');
  protected readonly passwordProblem = signal<'too_short' | 'too_long' | 'failed' | null>(null);

  protected readonly student = computed(() => this.invitation()?.roles.includes('STUDENT_OS') ?? false);
  protected readonly role = computed(() => this.roleText(this.invitation()?.roles ?? []));
  protected readonly inviter = computed(() => {
    const inv = this.invitation();
    if (!inv?.inviterName) return '';
    const role = this.roleText(inv.inviterRoles);
    return role ? `${inv.inviterName}, ${role}` : inv.inviterName;
  });
  protected readonly children = computed(() =>
    (this.invitation()?.children ?? []).map((c) => `${c.name} (${c.gradeLabel || this.grade(c.grade)})`).join(' · '),
  );
  protected readonly classAndCoach = computed(() => {
    const inv = this.invitation();
    return [inv?.className, inv?.coachName ? this.i18n.t('auth.invite.coach', { name: inv.coachName }) : '']
      .filter(Boolean)
      .join(' · ');
  });
  protected readonly until = computed(() => {
    const inv = this.invitation();
    return inv ? zurichDay(inv.expiresAt) : '';
  });
  protected readonly locale = computed(() => this.i18n.locale());
  protected readonly languageName = computed(() => this.i18n.t(LANGUAGE_KEYS[this.i18n.locale()]));
  protected readonly methods = computed(() =>
    (this.invitation()?.methods ?? [])
      .filter((m) => m !== 'PASSKEY' || this.passkeys.supported)
      .map((m) => ({ key: m, ...METHODS[m] })),
  );
  protected readonly chosen = computed(() => METHODS[this.method()]);

  constructor() {
    // A second link opened in the same tab changes only the fragment: the page checks it anew.
    inject(ActivatedRoute)
      .fragment.pipe(takeUntilDestroyed())
      .subscribe((fragment) => {
        this.token = fragment ?? '';
        this.state.set('checking');
        this.invitation.set(null);
        this.person = null;
        void this.check(this.token);
      });
  }

  private async check(token: string): Promise<void> {
    try {
      const inv = token ? await this.signIn.checkInvitation(token) : null;
      // Another link was opened meanwhile: its check decides.
      if (token !== this.token) return;
      if (!inv) {
        this.state.set('expired');
        return;
      }
      // The page opens in the language the school has for the person.
      const locale = LOCALES.find((l) => l === inv.locale);
      if (locale && locale !== this.i18n.locale()) await this.appearance.choose({ locale });
      this.invitation.set(inv);
      this.method.set(inv.methods[0] ?? 'LINK');
      this.state.set('invite');
    } catch {
      this.state.set('failed');
    }
  }

  protected language(locale: Locale): Promise<void> {
    return this.appearance.choose({ locale });
  }

  protected async accept(): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    try {
      const person = await this.signIn.acceptInvitation(this.token, this.i18n.locale());
      if (person) {
        this.person = person;
        // The new account starts in the school's default scheme, on this device from now on (UJ-11.S15).
        await this.appearance.choose({ scheme: this.school.defaultScheme() });
        this.state.set('accepted');
      } else {
        // Used, replaced or expired between opening the page and the click.
        this.state.set('expired');
      }
    } catch {
      this.state.set('failed');
    } finally {
      this.busy.set(false);
    }
  }

  protected async finish(): Promise<void> {
    const method = this.method();
    if (method === 'LINK') {
      await this.leave();
      return;
    }
    if (method === 'PASSKEY') {
      this.state.set('passkey');
      return;
    }
    if (method === 'PASSWORD') {
      this.password.set('');
      this.passwordProblem.set(null);
      this.state.set('password');
      return;
    }
    // The provider is connected to the account this page just signed in (slice 1C.4): the browser goes
    // to Google or Microsoft and comes back to the start page.
    this.document.defaultView?.location.assign(`/auth/oauth/${method.toLowerCase()}/link`);
  }

  protected readonly recoveryCodes = signal<string[]>([]);

  /** The passkey is stored: a staff member puts her recovery codes away first, everyone else goes on. */
  protected async stored(codes: string[]): Promise<void> {
    this.person = this.auth.person() ?? this.person;
    if (codes.length === 0) return this.leave();
    this.recoveryCodes.set(codes);
    this.state.set('codes');
  }

  /** Into the portal, or to what the session still needs. */
  protected async leave(): Promise<void> {
    await this.navigation.goTo(this.person ? homeOf(this.person) : '/', { replaceUrl: true });
  }

  /** The last step of *Passwort*: sets it, then opens the start page (or the second factor's set-up for staff). */
  protected async savePassword(event: Event): Promise<void> {
    event.preventDefault();
    if (this.busy()) return;
    // Characters as the server counts them (code points).
    if ([...this.password()].length < this.min) {
      this.passwordProblem.set('too_short');
      return;
    }
    this.busy.set(true);
    this.passwordProblem.set(null);
    try {
      const answer = await this.signIn.setPassword(this.password());
      if (answer === 'too_short' || answer === 'too_long') {
        this.passwordProblem.set(answer);
        return;
      }
      // A fresh account has no password to replace: any other refusal is unexpected here.
      if (answer !== 'saved') {
        this.passwordProblem.set('failed');
        return;
      }
      await this.leave();
    } catch {
      this.passwordProblem.set('failed');
    } finally {
      this.busy.set(false);
    }
  }

  private roleText(roles: readonly string[]): string {
    const first = ROLE_ORDER.find((r) => roles.includes(r));
    return first ? this.i18n.t(`shell.role.${first}`) : '';
  }

  private grade(grade: number): string {
    if (grade < 0) return this.i18n.t('auth.invite.grade.noGrade');
    if (grade === 0) return this.i18n.t('auth.invite.grade.playgroup');
    if (grade <= 2) return this.i18n.t('auth.invite.grade.kg');
    if (grade <= 8) return this.i18n.t('auth.invite.grade.primary', { n: grade - 2 });
    if (grade <= 11) return this.i18n.t('auth.invite.grade.os', { n: grade - 2 });
    return this.i18n.t('auth.invite.grade.tenth');
  }
}
