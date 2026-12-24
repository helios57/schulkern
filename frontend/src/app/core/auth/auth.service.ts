import { setOwnGradeLabels } from '../school';
import { Injectable, inject, signal } from '@angular/core';
import { PageOwner, SERVER_WAIT_MS } from '../page-owner';
import { SessionEnd } from '../session-end';

/** The server's answer to a request for a sign-in link. It is the same for every address. */
export interface LinkAnswer {
  /** False when the address has used up its links of this hour: nothing was sent. */
  sent: boolean;
  /** The server's instant (RFC 3339, Europe/Zurich). */
  at: string;
  /** How many more links the address can ask for in this hour. */
  remaining: number;
  /** From when the address can ask again; null while links remain. */
  nextAt: string | null;
}

/** How far a session has come: only FULL may open the socket (UJ-01.S3). */
export type SessionState = 'FULL' | 'MFA_SETUP_REQUIRED' | 'MFA_REQUIRED';

/** Who a sign-in link or a session belongs to. */
export interface Person {
  /** The account of the session; absent for a sign-in link that is only looked at; "device:<id>" for a tablet. */
  id?: string;
  name: string;
  email: string;
  locale: string;
  /** The state of the session; absent for a sign-in link that is only looked at. */
  state?: SessionState;
  /** The view of a paired tablet ("kitchen"), which has no person: name is the device's then. */
  device?: string;
  /** A person on a shared tablet: her session ends after so many minutes without use. */
  idle_minutes?: number;
  /** The ways the account can confirm its second factor; absent without one. */
  factors?: Factor[];
  /** The session was opened with a recovery link: the set-up says that nothing old counts any more. */
  recovered?: boolean;
}

/** A second factor of an account: the authenticator app, or a passkey (slice 5C.1). */
export type Factor = 'TOTP' | 'PASSKEY';

/** Where a session in a state goes: the set-up, the code prompt, or the signed-in area. */
export function homeOf(person: Person): string {
  if (person.state === 'MFA_SETUP_REQUIRED') return '/account/second-factor';
  if (person.state === 'MFA_REQUIRED') return '/login/totp';
  return '/';
}

/** How long someone who can move on without the answer waits for the check of her session. */
export const SESSION_WAIT_MS = SERVER_WAIT_MS;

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

/** A request that did not get its answer: a status name, and a message for the log, never for a person. */
export class AuthError extends Error {
  constructor(
    readonly code: 'INVALID_EMAIL' | 'STEP_UP_REQUIRED' | 'UNAVAILABLE',
    message: string,
    options?: ErrorOptions,
  ) {
    super(message, options);
    this.name = 'AuthError';
  }
}

/** Nobody answered: no network, or a server that is away for the moment. It says nothing about the session. */
export class NoAnswer extends AuthError {
  constructor(path: string, options?: ErrorOptions) {
    super('UNAVAILABLE', path, options);
  }
}

const JSON_HEADERS = { 'Content-Type': 'application/json; charset=utf-8', Accept: 'application/json' };

/** The sign-in endpoints of the server (/auth/…). The session lives in two HttpOnly cookies the page never sees. */
@Injectable({ providedIn: 'root' })
export class AuthService {
  /** The address the last sign-in link was asked for, with the server's answer; the "link sent" page shows it. */
  readonly pending = signal<{ email: string; answer: LinkAnswer } | null>(null);
  /** This browser is a shared tablet whose pairing has ended, or that still shows its code (slice 3A.5): /device is its page. */
  readonly deviceEnded = signal(false);
  /** The signed-in person, once session() or confirmLink() has answered. */
  readonly person = signal<Person | null>(null);
  /** See ahead(). */
  private first: Promise<Response> | undefined;
  private readonly owner = inject(PageOwner);
  private readonly sessionEnd = inject(SessionEnd);

  /** POST /auth/magic-link: the server mails a single-use link if an account has the address. */
  async requestLink(email: string): Promise<LinkAnswer> {
    const response = await this.post('/auth/magic-link', { email });
    if (response.status === 400) throw new AuthError('INVALID_EMAIL', 'The server takes the text for no email address');
    const body = await this.json<{ sent: boolean; at: string; remaining: number; next_at: string }>(response);
    const answer: LinkAnswer = {
      sent: body.sent,
      at: body.at,
      remaining: body.remaining,
      nextAt: body.next_at || null,
    };
    this.pending.set({ email, answer });
    return answer;
  }

  /** Whose link the token is, without using it up; null when the link is unknown, used or too old. */
  async checkLink(token: string): Promise<Person | null> {
    const response = await this.post('/auth/magic-link/check', { token });
    return response.status === 410 ? null : this.json<Person>(response);
  }

  /** The click that signs in: redeems the link and opens the session on this device; null when the link is not valid. */
  async confirmLink(token: string): Promise<Person | null> {
    const response = await this.post('/auth/magic-link/confirm', { token });
    if (response.status === 410) return null;
    const person = await this.json<Person>(response);
    await this.signedIn(person);
    return person;
  }

  /** What an invitation offers, without using it up; null when it is unknown, used or too old. */
  async checkInvitation(token: string): Promise<Invitation | null> {
    const response = await this.post('/auth/invite/check', { token });
    if (response.status === 410) return null;
    const b = await this.json<{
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
    const response = await this.post('/auth/invite/accept', { token, locale });
    if (response.status === 410) return null;
    const person = await this.json<Person>(response);
    await this.signedIn(person);
    return person;
  }

  /** Asks for the session of the page's first navigation at once; session() takes the answer. The pages before the sign-in need none. */
  ahead(): void {
    if (/^\/(login|demo|invite|device)(\/|$)/.test(location.pathname)) return;
    this.first = this.ask('/auth/session', 'GET');
    // Nobody waits for it yet: session() meets the error.
    this.first.catch(() => undefined);
  }

  /**
   * The signed-in person, or null. When the short-lived session cookie has run out, the refresh
   * cookie renews it once (POST /auth/refresh).
   */
  async session(limitMs?: number): Promise<Person | null> {
    const over = this.sessionEnd.ended;
    const first = this.first;
    this.first = undefined;
    let response = await (first ?? this.ask('/auth/session', 'GET', limitMs));
    if (response.status === 401) response = await this.ask('/auth/refresh', 'POST', limitMs);
    const person = response.status === 401 ? null : await this.json<Person>(response);
    // She signed out while the question was on its way: the answer is about a session that is over.
    if (this.owner.signOutDue || (this.sessionEnd.ended && !over)) return null;
    this.deviceEnded.set(person === null && (await this.problem(response)).startsWith('device_'));
    await this.owner.mine(person?.id);
    this.owner.claim(person?.id, person?.name);
    this.person.set(person);
    return person;
  }

  /** The error name of a refused request, "" without one. */
  private async problem(response: Response): Promise<string> {
    const body = (await response.json().catch(() => ({}))) as { error?: string };
    return body.error ?? '';
  }

  /** Tells the server that the person uses her session on a shared tablet; false once it is hers no more (no answer changes nothing). */
  async stillSignedIn(): Promise<boolean> {
    try {
      const response = await this.send('/auth/refresh', { method: 'POST' });
      if (response.status === 401) return false;
      if (!response.ok) return true;
      const { id, device } = await this.json<Person>(response);
      // The browser is the tablet again: her page decides what becomes of what waits (watchSharedTablet).
      if (device) return false;
      await this.owner.mine(id);
      return true;
    } catch {
      return true;
    }
  }

  /** POST /auth/device/code: a new code for this tablet to show (slice 3A.5), or why there is none: it is paired, or a person is signed in. */
  async deviceCode(): Promise<{ code: string; expiresAt: string } | { paired: true } | { signedIn: string }> {
    const body = await this.json<{ code: string; expires_at: string; paired?: boolean; signed_in?: string }>(
      await this.post('/auth/device/code', {}),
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
      const response = await this.send('/auth/device/state', { method: 'POST' });
      if (response.ok) return (await this.json<{ signed_in?: string }>(response)).signed_in ? 'signedIn' : 'paired';
      return response.status !== 401 || (await this.problem(response)) === 'device_waiting' ? 'waiting' : 'none';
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
    const response = await this.post('/auth/totp/setup', current ? { current } : {});
    this.checkStepUp(response);
    const refused = await this.presenceProblem(response);
    if (refused) return refused;
    return { ok: true, setup: await this.json<TotpSetup>(response) };
  }

  /**
   * The first code of the set-up; when it is right, the 10 recovery codes (shown this one time).
   * An older full session sends its current password too (see startTotpSetup).
   */
  async activateTotp(code: string, current = ''): Promise<ActivateAnswer> {
    const response = await this.post('/auth/totp/activate', current ? { code, current } : { code });
    this.checkStepUp(response);
    const refused = await this.presenceProblem(response);
    if (refused) return refused;
    if (response.status === 422) return { ok: false, problem: 'wrong' };
    const body = await this.json<{ recovery_codes: string[] }>(response);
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
    if (answer.ok) this.person.set(answer.value);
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
      await this.send('/auth/refresh', { method: 'POST' });
      answer = (await this.code<Person>(path, code))!;
    }
    // The cookies may be another person's by now: her code never confirms what this page asked for.
    if (answer.ok) await this.owner.mine(answer.value.id);
    return answer;
  }

  private async code<T>(path: string, code: string): Promise<CodeAnswer<T>>;
  private async code<T>(path: string, code: string, unauthorizedAsNull: true): Promise<CodeAnswer<T> | null>;
  private async code<T>(path: string, code: string, unauthorizedAsNull = false): Promise<CodeAnswer<T> | null> {
    const response = await this.post(path, { code });
    if (unauthorizedAsNull && response.status === 401) return null;
    if (response.status === 422) return { ok: false, problem: 'wrong' };
    if (response.status === 429) {
      const body = (await response.json().catch(() => ({}))) as { next_at?: string };
      return { ok: false, problem: 'limited', nextAt: body.next_at ?? '' };
    }
    return { ok: true, value: await this.json<T>(response) };
  }

  /**
   * POST /auth/password/sign-in: signs in with the address and the password. A staff session then
   * still needs its second factor (homeOf). Every wrong combination gets the same answer.
   */
  async signInWithPassword(email: string, password: string): Promise<PasswordAnswer> {
    const response = await this.post('/auth/password/sign-in', { email, password });
    if (response.status === 400) throw new AuthError('INVALID_EMAIL', 'The server takes the text for no email address');
    if (response.status === 401) return { ok: false, problem: 'wrong' };
    if (response.status === 429) {
      const body = (await response.json().catch(() => ({}))) as { next_at?: string };
      return { ok: false, problem: 'limited', nextAt: body.next_at ?? '' };
    }
    const person = await this.json<Person>(response);
    await this.signedIn(person);
    return { ok: true, person };
  }

  /** POST /auth/password: sets the password of the signed-in account; the server mails the person. */
  async setPassword(password: string, current = ''): Promise<SetPasswordAnswer> {
    const response = await this.post('/auth/password', { password, current });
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
    const body = await this.json<{ profiles: DemoProfile[] }>(
      await this.send('/auth/demo/profiles', { method: 'GET' }),
    );
    return body.profiles;
  }

  /** Signs in as a demo profile on a demo instance: no link, no code. Null when the profile is gone. */
  async demoSignIn(persona: string): Promise<Person | null> {
    const response = await this.post('/auth/demo/sign-in', { persona });
    if (response.status === 404) return null;
    const person = await this.json<Person>(response);
    await this.signedIn(person);
    return person;
  }

  /** She signs out on this page: the end of the session that follows needs no word (SessionStore). */
  signingOut = false;

  /**
   * Ends the session here at once, and on the server as soon as it can be asked (PageOwner.signOut). True when this browser is a shared
   * tablet, which goes back to its view (slice 3A.5).
   */
  async signOut(): Promise<boolean> {
    this.signingOut = true;
    // Whoever signs in anew to prove that it is she finds again what waits; the menu has asked and wiped before (Shell).
    await this.sessionEnd.end('ended');
    try {
      return (await this.owner.signOut()).headers.has('X-Device');
    } catch (error) {
      console.warn('Signing out did not reach the server yet', error);
      return false;
    } finally {
      this.person.set(null);
      // The next person on this device reads her own school's labels, not this one's.
      setOwnGradeLabels([]);
    }
  }

  /** The person has signed in on this page. */
  async signedIn(person: Person): Promise<void> {
    // The page of the one before her is hers no more: it is loaded anew where her session goes.
    await this.owner.mine(person.id, homeOf(person));
    this.owner.claim(person.id, person.name);
    this.person.set(person);
    this.pending.set(null);
  }

  /**
   * A POST of a page that may have been open for a while (Passkeys): a session cookie that has run out is
   * renewed once and the request sent again.
   */
  async postAsSession(path: string, body: unknown): Promise<Response> {
    const response = await this.post(path, body);
    if (response.status !== 401) return response;
    const { error } = (await response
      .clone()
      .json()
      .catch(() => ({}))) as { error?: string };
    if (error !== 'no_session') return response;
    await this.send('/auth/refresh', { method: 'POST' });
    return this.post(path, body);
  }

  private post(path: string, body: unknown): Promise<Response> {
    return this.send(path, { method: 'POST', headers: JSON_HEADERS, body: JSON.stringify(body) });
  }

  private async send(path: string, init: RequestInit, limitMs?: number): Promise<Response> {
    try {
      return await this.owner.fetch(path, init, limitMs);
    } catch (cause) {
      throw new NoAnswer(path, { cause });
    }
  }

  /** Asks about the session. What the proxy says for a server that is away is no answer. */
  private async ask(path: string, method: string, limitMs?: number): Promise<Response> {
    const response = await this.send(path, { method }, limitMs);
    if ([502, 503, 504].includes(response.status)) throw new NoAnswer(path);
    return response;
  }

  /**
   * Whether the person of this page moves on between its pages while the server cannot be asked (issue 399): the page was opened for her in this very
   * state, and her session has not ended here. Whoever has a short session on a shared tablet waits: nobody would end it.
   */
  movesOn(state: SessionState): boolean {
    const person = this.person();
    return (
      !!person &&
      !this.sessionEnd.ended &&
      !this.owner.signOutDue &&
      !person.idle_minutes &&
      (person.state ?? 'FULL') === state
    );
  }

  /** The JSON of a good answer; AuthError UNAVAILABLE for any other. */
  async json<T>(response: Response): Promise<T> {
    if (!response.ok) throw new AuthError('UNAVAILABLE', `The server answered ${response.status}`);
    try {
      return (await response.json()) as T;
    } catch (cause) {
      throw new AuthError('UNAVAILABLE', 'The answer of the server is not JSON', { cause });
    }
  }
}
