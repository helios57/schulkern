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

/** The session of this page (/auth/…; what the sign-in pages alone ask is SignIn). It lives in two HttpOnly cookies the page never sees. */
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
  async problem(response: Response): Promise<string> {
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

  /** A POST with a JSON body; NoAnswer when nobody answers. */
  post(path: string, body: unknown): Promise<Response> {
    return this.send(path, { method: 'POST', headers: JSON_HEADERS, body: JSON.stringify(body) });
  }

  /** A request under the account of this page (PageOwner); NoAnswer when nobody answers. */
  async send(path: string, init: RequestInit, limitMs?: number): Promise<Response> {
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
