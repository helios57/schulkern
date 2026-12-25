import { Injectable, inject } from '@angular/core';
import { PageOwner } from '../page-owner';
import { AuthError, AuthService, LinkAnswer, Person } from './auth.service';

/** A sign-in method step 2 of an invitation offers. */
export type SignInMethod = 'LINK' | 'GOOGLE' | 'MICROSOFT' | 'PASSKEY' | 'PASSWORD';

/** An invitation as its page shows it before it is accepted (board Invite, step 1). */
export interface Invitation {
  firstName: string;
  lastName: string;
  email: string;
  /** The role names, e.g. ["GUARDIAN"]. */
  roles: string[];
  locale: string;
  /** Who sent it, with the roles; empty when that account is gone. */
  inviterName: string;
  inviterRoles: string[];
  /** When the link stops working (RFC 3339). */
  expiresAt: string;
  /** A guardian's children with their grade (-1 without a current enrolment). */
  children: { name: string; grade: number; gradeLabel: string }[];
  /** A student's class and coach. */
  className: string;
  coachName: string;
  /** The methods of step 2, in their order. */
  methods: SignInMethod[];
}

/** The pending set-up of the second factor, as the set-up page shows it. */
export interface TotpSetup {
  /** The secret in Base32, in groups of four. */
  secret: string;
  issuer: string;
  account: string;
}

/** The answer to a second-factor code: accepted, wrong or used, or too many attempts until a time. */
export type CodeAnswer<T> =
  { ok: true; value: T } | { ok: false; problem: 'wrong' } | { ok: false; problem: 'limited'; nextAt: string };

/** The answer to the start of the set-up of a second factor (UJ-11.S12). */
export type SetupAnswer =
  | { ok: true; setup: TotpSetup }
  | { ok: false; problem: 'presence' | 'wrong_password' }
  | { ok: false; problem: 'limited'; nextAt: string };

/** The answer to the first code of the set-up. */
export type ActivateAnswer =
  | { ok: true; value: string[] }
  | { ok: false; problem: 'wrong' | 'presence' | 'wrong_password' }
  | { ok: false; problem: 'limited'; nextAt: string };

/** The answer to a password sign-in: signed in, a wrong combination, or locked out until a time. */
export type PasswordAnswer =
  { ok: true; person: Person } | { ok: false; problem: 'wrong' } | { ok: false; problem: 'limited'; nextAt: string };

/** The answer to setting a password: saved, or the rule it breaks (nothing was saved). */
export type SetPasswordAnswer =
  | 'saved'
  | 'too_short'
  | 'too_long'
  /** An existing password is replaced from a session older than 10 minutes: type the current one. */
  | 'current_required'
  /** A first password from a session older than 10 minutes: sign in again first. */
  | 'sign_in_again'
  | 'wrong_current'
  /** Too many wrong current passwords: locked out until a time (RFC 3339). */
  | { limited: string };

/** The shortest password, in characters (the server checks it too). */
export const PASSWORD_MIN = 12;

/** The longest password, in characters (auth.PasswordMaxLength on the server). */
export const PASSWORD_MAX = 256;

/** A profile of the demo start page (GET /auth/demo/profiles): a persona with its roles. */
export interface DemoProfile {
  /** The persona ID, e.g. "UP-09". */
  persona: string;
  name: string;
  /** The role names, e.g. ["SCHOOL_ADMIN"]. */
  roles: string[];
}

/**
 * The requests of the pages that sign somebody in or keep her password and her second factor. They load with those pages; what every page needs
 * of the session is AuthService, a part of the first package (REQ-TECH-SYS-004).
 */
@Injectable({ providedIn: 'root' })
export class SignIn {
  private readonly auth = inject(AuthService);
  private readonly owner = inject(PageOwner);

  /** POST /auth/magic-link: the server mails a single-use link if an account has the address. */
  async requestLink(email: string): Promise<LinkAnswer> {
    const response = await this.auth.post('/auth/magic-link', { email });
    if (response.status === 400) throw new AuthError('INVALID_EMAIL', 'The server takes the text for no email address');
    const body = await this.auth.json<{ sent: boolean; at: string; remaining: number; next_at: string }>(response);
    const answer: LinkAnswer = {
      sent: body.sent,
      at: body.at,
      remaining: body.remaining,
      nextAt: body.next_at || null,
    };
    this.auth.pending.set({ email, answer });
    return answer;
  }

  /** Whose link the token is, without using it up; null when the link is unknown, used or too old. */
  async checkLink(token: string): Promise<Person | null> {
    const response = await this.auth.post('/auth/magic-link/check', { token });
    return response.status === 410 ? null : this.auth.json<Person>(response);
  }

  /** The click that signs in: redeems the link and opens the session on this device; null when the link is not valid. */
  async confirmLink(token: string): Promise<Person | null> {
    const response = await this.auth.post('/auth/magic-link/confirm', { token });
    if (response.status === 410) return null;
    const person = await this.auth.json<Person>(response);
    await this.auth.signedIn(person);
    return person;
  }

  /** What an invitation offers, without using it up; null when it is unknown, used or too old. */
  async checkInvitation(token: string): Promise<Invitation | null> {
    const response = await this.auth.post('/auth/invite/check', { token });
    if (response.status === 410) return null;
    const b = await this.auth.json<{
      first_name: string;
      last_name: string;
      email: string;
      roles: string[];
      locale: string;
      inviter_name: string;
      inviter_roles: string[];
      expires_at: string;
      children: { name: string; grade: number; grade_label?: string }[];
      class_name: string;
      coach_name: string;
      methods: SignInMethod[];
    }>(response);
    return {
      firstName: b.first_name,
      lastName: b.last_name,
      email: b.email,
      roles: b.roles,
      locale: b.locale,
      inviterName: b.inviter_name,
      inviterRoles: b.inviter_roles,
      expiresAt: b.expires_at,
      children: b.children.map((c) => ({ name: c.name, grade: c.grade, gradeLabel: c.grade_label ?? '' })),
      className: b.class_name,
      coachName: b.coach_name,
      methods: b.methods,
    };
  }

  /** The click "Einladung annehmen": activates the account in the chosen language and signs in this device; null when the invitation is not valid. */
  async acceptInvitation(token: string, locale: string): Promise<Person | null> {
    const response = await this.auth.post('/auth/invite/accept', { token, locale });
    if (response.status === 410) return null;
    const person = await this.auth.json<Person>(response);
    await this.auth.signedIn(person);
    return person;
  }

  /** POST /auth/device/code: a new code for this tablet to show (slice 3A.5), or why there is none: it is paired, or a person is signed in. */
  async deviceCode(): Promise<{ code: string; expiresAt: string } | { paired: true } | { signedIn: string }> {
    const body = await this.auth.json<{ code: string; expires_at: string; paired?: boolean; signed_in?: string }>(
      await this.auth.post('/auth/device/code', {}),
    );
    if (body.paired) return { paired: true };
    if (body.signed_in !== undefined) return { signedIn: body.signed_in };
    return { code: body.code, expiresAt: body.expires_at };
  }

  /**
   * Whether the code was confirmed: 'paired' (the session of the device is open), 'waiting', 'signedIn' (a person signed in in another tab),
   * or 'none' (it has expired). The question never counts as a use of a person's session.
   */
  async deviceState(): Promise<'paired' | 'waiting' | 'signedIn' | 'none'> {
    try {
      const response = await this.auth.send('/auth/device/state', { method: 'POST' });
      if (response.ok)
        return (await this.auth.json<{ signed_in?: string }>(response)).signed_in ? 'signedIn' : 'paired';
      return response.status !== 401 || (await this.auth.problem(response)) === 'device_waiting' ? 'waiting' : 'none';
    } catch {
      // The server restarts or the network is away: the code stays, the next question follows.
      return 'waiting';
    }
  }

  /**
   * POST /auth/totp/setup: the pending set-up of the second factor (the same secret until it is
   * active). A full session older than 10 minutes proves it is her with the current password
   * (`current`): without it the answer is 'presence' (409), a wrong one 'wrong_password' (401).
   */
  async startTotpSetup(current = ''): Promise<SetupAnswer> {
    const response = await this.auth.post('/auth/totp/setup', current ? { current } : {});
    this.checkStepUp(response);
    const refused = await this.presenceProblem(response);
    if (refused) return refused;
    return { ok: true, setup: await this.auth.json<TotpSetup>(response) };
  }

  /**
   * The first code of the set-up; when it is right, the 10 recovery codes (shown this one time).
   * An older full session sends its current password too (see startTotpSetup).
   */
  async activateTotp(code: string, current = ''): Promise<ActivateAnswer> {
    const response = await this.auth.post('/auth/totp/activate', current ? { code, current } : { code });
    this.checkStepUp(response);
    const refused = await this.presenceProblem(response);
    if (refused) return refused;
    if (response.status === 422) return { ok: false, problem: 'wrong' };
    const body = await this.auth.json<{ recovery_codes: string[] }>(response);
    return { ok: true, value: body.recovery_codes };
  }

  /** 403: an account whose factor is a passkey confirms with it before it adds the app (StepUp.run). */
  private checkStepUp(response: Response): void {
    if (response.status === 403) throw new AuthError('STEP_UP_REQUIRED', 'The set-up needs the second factor again');
  }

  /** 409 wrong_state, 401 invalid_credentials and 429 of a step that proves presence; null for any other answer. */
  private async presenceProblem(
    response: Response,
  ): Promise<
    { ok: false; problem: 'presence' | 'wrong_password' } | { ok: false; problem: 'limited'; nextAt: string } | null
  > {
    if (response.status === 409) return { ok: false, problem: 'presence' };
    if (response.status === 429) {
      const body = (await response.json().catch(() => ({}))) as { next_at?: string };
      return { ok: false, problem: 'limited', nextAt: body.next_at ?? '' };
    }
    if (response.status === 401) {
      const body = (await response
        .clone()
        .json()
        .catch(() => ({}))) as { error?: string };
      if (body.error === 'invalid_credentials') return { ok: false, problem: 'wrong_password' };
    }
    return null;
  }

  /** The code at sign-in (TOTP or, with recovery, a recovery code); a right one makes the session full. */
  async verifyCode(code: string, recovery: boolean): Promise<CodeAnswer<Person>> {
    const answer = await this.code<Person>(recovery ? '/auth/recovery/verify' : '/auth/totp/verify', code);
    if (answer.ok) this.auth.person.set(answer.value);
    return answer;
  }

  /**
   * The step-up of a signed-in session (REQ-TECH-SEC-010, UJ-11.S2): the code (TOTP or a recovery
   * code) renews the session's second factor for 10 minutes. The page has been open a while, so a
   * session cookie that has run out is renewed once first.
   */
  async stepUp(code: string, recovery: boolean): Promise<CodeAnswer<Person>> {
    const path = recovery ? '/auth/recovery/verify' : '/auth/totp/verify';
    const first = await this.code<Person>(path, code, true);
    let answer = first;
    if (answer === null) {
      await this.auth.send('/auth/refresh', { method: 'POST' });
      answer = (await this.code<Person>(path, code))!;
    }
    // The cookies may be another person's by now: her code never confirms what this page asked for.
    if (answer.ok) await this.owner.mine(answer.value.id);
    return answer;
  }

  private async code<T>(path: string, code: string): Promise<CodeAnswer<T>>;
  private async code<T>(path: string, code: string, unauthorizedAsNull: true): Promise<CodeAnswer<T> | null>;
  private async code<T>(path: string, code: string, unauthorizedAsNull = false): Promise<CodeAnswer<T> | null> {
    const response = await this.auth.post(path, { code });
    if (unauthorizedAsNull && response.status === 401) return null;
    if (response.status === 422) return { ok: false, problem: 'wrong' };
    if (response.status === 429) {
      const body = (await response.json().catch(() => ({}))) as { next_at?: string };
      return { ok: false, problem: 'limited', nextAt: body.next_at ?? '' };
    }
    return { ok: true, value: await this.auth.json<T>(response) };
  }

  /**
   * POST /auth/password/sign-in: signs in with the address and the password. A staff session then
   * still needs its second factor (homeOf). Every wrong combination gets the same answer.
   */
  async signInWithPassword(email: string, password: string): Promise<PasswordAnswer> {
    const response = await this.auth.post('/auth/password/sign-in', { email, password });
    if (response.status === 400) throw new AuthError('INVALID_EMAIL', 'The server takes the text for no email address');
    if (response.status === 401) return { ok: false, problem: 'wrong' };
    if (response.status === 429) {
      const body = (await response.json().catch(() => ({}))) as { next_at?: string };
      return { ok: false, problem: 'limited', nextAt: body.next_at ?? '' };
    }
    const person = await this.auth.json<Person>(response);
    await this.auth.signedIn(person);
    return { ok: true, person };
  }

  /** POST /auth/password: sets the password of the signed-in account; the server mails the person. */
  async setPassword(password: string, current = ''): Promise<SetPasswordAnswer> {
    const response = await this.auth.post('/auth/password', { password, current });
    if (response.ok) return 'saved';
    const body = (await response.json().catch(() => ({}))) as { error?: string; next_at?: string };
    if (response.status === 422) return body.error === 'too_long' ? 'too_long' : 'too_short';
    if (response.status === 403 && body.error === 'current_required') return 'current_required';
    if (response.status === 403 && body.error === 'sign_in_again') return 'sign_in_again';
    if (response.status === 401 && body.error === 'invalid_credentials') return 'wrong_current';
    if (response.status === 429) return { limited: body.next_at ?? '' };
    throw new AuthError('UNAVAILABLE', `The server answered ${response.status}`);
  }

  /** The demo profiles of a demo instance (UJ-13.S11). */
  async demoProfiles(): Promise<DemoProfile[]> {
    const body = await this.auth.json<{ profiles: DemoProfile[] }>(
      await this.auth.send('/auth/demo/profiles', { method: 'GET' }),
    );
    return body.profiles;
  }

  /** Signs in as a demo profile on a demo instance: no link, no code. Null when the profile is gone. */
  async demoSignIn(persona: string): Promise<Person | null> {
    const response = await this.auth.post('/auth/demo/sign-in', { persona });
    if (response.status === 404) return null;
    const person = await this.auth.json<Person>(response);
    await this.auth.signedIn(person);
    return person;
  }
}
