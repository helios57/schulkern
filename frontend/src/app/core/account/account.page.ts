import { NgComponentOutlet } from '@angular/common';
import { ChangeDetectionStrategy, Component, Signal, Type, computed, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import commCss from '../../../styles/comm.css' with { loader: 'file' };
import lettersCss from '../../../styles/letters.css' with { loader: 'file' };
import {
  AccountServiceDefinition,
  AccountSession,
  GetSignInMethodsResponse,
} from '../../../gen/schulkern/account/v1/account';
import { CalendarKind } from '../../../gen/schulkern/account/v1/calendar';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { Button } from '../../ui/button';
import { Card } from '../../ui/card';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { PASSWORD_MAX, PASSWORD_MIN, SignIn } from '../auth/sign-in';
import { StepUpCancelled } from '../auth/step-up';
import { zurichDay, zurichTime } from '../format/zurich-time';
import { I18n, I18nKey, Locale } from '../i18n/i18n';
import { when } from '../notifications/notifications.store';
import { lazyCard } from '../lazy-card';
import { SessionStore } from '../rpc/session.store';
import { loadStyles } from '../styles';
import { School } from '../school';
import { AccountApi } from './account.api';
import { CalendarExport } from './calendar-export';
import { browserName, deviceName } from './device-names';
import { NotificationChoicePanel } from './notification-choice';
import { PasskeyMethod } from './passkey-method';

/** Each language's name in its own language (the language switch's names). */
const LANGUAGE_NAMES: Readonly<Record<Locale, I18nKey>> = {
  'de-CH': 'shell.lang.name.de-CH',
  'fr-CH': 'shell.lang.name.fr-CH',
  'it-CH': 'shell.lang.name.it-CH',
  en: 'shell.lang.name.en',
};

/** Roles for which the second factor is optional (AUTH-AND-SECURITY §1). */
const GUARDIAN_OR_STUDENT = [Role.ROLE_GUARDIAN, Role.ROLE_STUDENT_OS];

type Problem = 'too_short' | 'too_long' | 'current_required' | 'sign_in_again' | 'wrong_current' | 'limited' | 'failed';

/**
 * Konto (board Account; slices 1C.1 and 1C.3): the profile, the sign-in methods and the devices. The sign-in link is
 * always active; *Passwort* is set or changed here (UJ-11.S14): at least 12 characters, checked on
 * this page and again by the server, which saves nothing that breaks the rule (UJ-11.E11) and mails
 * the person about the new method. A demo session cannot set one: its persona is shared. Below are
 * the second factor (optional for guardians and students, UJ-11.S12) and the devices and sessions
 * with *Abmelden* per device (UJ-11.S1) and *Überall abmelden* (UJ-11.S9).
 */
@Component({
  selector: 'sk-account-page',
  imports: [
    Button,
    CalendarExport,
    Card,
    Chip,
    Field,
    Icon,
    Input,
    NgComponentOutlet,
    NotificationChoicePanel,
    PasskeyMethod,
    RouterLink,
  ],
  providers: [AccountApi],
  templateUrl: './account.page.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class AccountPage {
  /** The calendars of *Kalender exportieren*; each section shows only for a person who has that calendar (slice 2E.2). */
  protected readonly calendarKinds = {
    student: CalendarKind.CALENDAR_KIND_STUDENT,
    family: CalendarKind.CALENDAR_KIND_FAMILY,
    teacher: CalendarKind.CALENDAR_KIND_TEACHER,
  };
  protected readonly i18n = inject(I18n);
  protected readonly session = inject(SessionStore);
  protected readonly school = inject(School);
  private readonly signIn = inject(SignIn);
  private readonly api = inject(AccountApi);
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

  protected readonly sessions = signal<AccountSession[] | null>(null);
  protected readonly secondFactor = signal(false);
  protected readonly status = signal('');
  protected readonly sessionsFailed = signal(false);
  protected readonly sessionBusy = signal(false);
  /** Überall abmelden waits for its confirmation. */
  protected readonly confirming = signal(false);

  /** Staff must use a second factor; for guardians and students it is optional. */
  /** She answers for her children, or for herself (slice 9B.20). */
  protected readonly family = computed(() => this.session.roles().some((r) => GUARDIAN_OR_STUDENT.includes(r)));
  protected readonly staff = computed(() => this.session.roles().some((r) => !GUARDIAN_OR_STUDENT.includes(r)));
  /** A demo session shares its persona's account with other visitors: it sets up no second factor. */
  protected readonly demo = computed(() => this.school.testing()?.demo === true);

  protected readonly name = computed(() => {
    const me = this.session.me();
    return me ? `${me.firstName} ${me.lastName}` : '';
  });
  protected readonly language = computed(() => this.i18n.t(LANGUAGE_NAMES[this.i18n.locale()]));
  /** The name offered for a new passkey: *iPhone von Mirjam*. */
  protected readonly passkeyName = computed(() => {
    const here = this.sessions()?.find((s) => s.current);
    const me = this.session.me();
    return here && me
      ? this.i18n.t('account.passkey.label.default', { device: this.device(here), name: me.firstName })
      : '';
  });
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
      case 'sign_in_again':
        return this.i18n.t('account.signin.password.signInAgain');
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

  /**
   * What the feature comm shows here, by view: a guardian its phone list (slice 8A.10), a teacher her quiet hours (8A.3). Loaded only when it is
   * on (ADR-24).
   */
  private readonly guardianCard = this.cardOf(
    Role.ROLE_GUARDIAN,
    async () => (await import('../../features/comm/guardian-card')).CommGuardianCard,
  );
  private readonly teacherCards = this.cardOf(
    Role.ROLE_TEACHER,
    async () => (await import('../../features/comm/teacher-cards')).TeacherCards,
  );
  protected readonly commPanel = computed(() => this.guardianCard() ?? this.teacherCards());

  /** Whoever signs papers of the school keeps the picture of her signature here (slice 9B.51); the card knows who does. */
  protected readonly signature = lazyCard(
    async () => (await Promise.all([import('../letters/own-signature'), loadStyles(lettersCss)]))[0].OwnSignature,
    () => [Role.ROLE_TEACHER, Role.ROLE_SCHOOL_ADMIN].includes(this.session.view()),
  );

  private cardOf(view: Role, load: () => Promise<Type<unknown>>): Signal<Type<unknown> | null> {
    return lazyCard(
      async () => (await Promise.all([load(), loadStyles(commCss)]))[0],
      () => this.session.view() === view && this.session.features().includes('comm'),
    );
  }

  constructor() {
    void this.load();
    void this.loadSessions();
  }

  /** A passkey came or went: the list, and with a removal the other devices. */
  protected reload(): void {
    void this.load();
    void this.loadSessions();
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
      const answer = await this.signIn.setPassword(password, this.current());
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
      await Promise.all([this.load(), this.loadSessions()]);
    } catch {
      this.problem.set('failed');
    } finally {
      this.busy.set(false);
    }
  }

  private async loadSessions(): Promise<void> {
    try {
      const answer = await this.api.sessions();
      this.sessions.set(answer.sessions);
      this.secondFactor.set(answer.secondFactor);
    } catch (error) {
      console.warn('the sessions did not load', error);
      this.sessionsFailed.set(true);
    }
  }

  protected device(s: AccountSession): string {
    return deviceName(this.i18n, s.device);
  }

  protected browser(s: AccountSession): string {
    return browserName(this.i18n, s.browser);
  }

  /** Jetzt for this device; Heute, 08:12 for today; else 02.10.2026, 19:40 (dd.MM.yyyy in every language). */
  protected last(s: AccountSession): string {
    if (s.current) return this.i18n.t('account.sessions.now');
    const w = when(s.lastSeenAt ?? new Date(0), this.session.me()?.today);
    return w.day === 'today'
      ? this.i18n.t('account.sessions.today', { time: w.time })
      : this.i18n.t('account.sessions.at', { date: w.date, time: w.time });
  }

  /** Abmelden: the device's session ends; another device's owner gets an email. */
  protected async signOut(s: AccountSession): Promise<void> {
    if (this.sessionBusy()) return;
    this.sessionBusy.set(true);
    this.sessionsFailed.set(false);
    const name = this.device(s);
    try {
      await this.api.endSession(s.id);
      this.status.set(
        s.current ? this.i18n.t('account.sessions.outHere') : this.i18n.t('account.sessions.out', { device: name }),
      );
      if (!s.current) await this.loadSessions();
    } catch (error) {
      console.warn('signing the device out failed', error);
      this.sessionsFailed.set(true);
    } finally {
      this.sessionBusy.set(false);
    }
  }

  /** Überall abmelden, after the confirmation (and the step-up with a second factor). */
  protected async signOutAll(): Promise<void> {
    if (this.sessionBusy()) return;
    this.sessionBusy.set(true);
    this.sessionsFailed.set(false);
    try {
      await this.api.endAllSessions();
      // The server closes every socket with 1008: every tab, this one too, goes to the login page.
      this.status.set(this.i18n.t('account.sessions.outAll'));
    } catch (error) {
      if (!(error instanceof StepUpCancelled)) {
        console.warn('signing out everywhere failed', error);
        this.sessionsFailed.set(true);
      }
    } finally {
      this.confirming.set(false);
      this.sessionBusy.set(false);
    }
  }
}
