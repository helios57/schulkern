import { Injectable, signal } from '@angular/core';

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

/** Who a sign-in link or a session belongs to. */
export interface Person {
  name: string;
  email: string;
  locale: string;
}

/** A request that did not get its answer: a status name, and a message for the log, never for a person. */
export class AuthError extends Error {
  constructor(
    readonly code: 'INVALID_EMAIL' | 'UNAVAILABLE',
    message: string,
    options?: ErrorOptions,
  ) {
    super(message, options);
    this.name = 'AuthError';
  }
}

const JSON_HEADERS = { 'Content-Type': 'application/json; charset=utf-8', Accept: 'application/json' };

/** The sign-in endpoints of the server (/auth/…). The session lives in two HttpOnly cookies the page never sees. */
@Injectable({ providedIn: 'root' })
export class AuthService {
  /** The address the last sign-in link was asked for, with the server's answer; the "link sent" page shows it. */
  readonly pending = signal<{ email: string; answer: LinkAnswer } | null>(null);
  /** The signed-in person, once session() or confirmLink() has answered. */
  readonly person = signal<Person | null>(null);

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
    this.person.set(person);
    this.pending.set(null);
    return person;
  }

  /**
   * The signed-in person, or null. When the short-lived session cookie has run out, the refresh
   * cookie renews it once (POST /auth/refresh).
   */
  async session(): Promise<Person | null> {
    let response = await this.send('/auth/session', { method: 'GET' });
    if (response.status === 401) response = await this.send('/auth/refresh', { method: 'POST' });
    const person = response.status === 401 ? null : await this.json<Person>(response);
    this.person.set(person);
    return person;
  }

  /** Ends the session on the server; the page forgets the person whatever the server answers. */
  async signOut(): Promise<void> {
    try {
      await this.send('/auth/logout', { method: 'POST' });
    } finally {
      this.person.set(null);
    }
  }

  private post(path: string, body: unknown): Promise<Response> {
    return this.send(path, { method: 'POST', headers: JSON_HEADERS, body: JSON.stringify(body) });
  }

  private async send(path: string, init: RequestInit): Promise<Response> {
    try {
      return await fetch(path, { credentials: 'same-origin', cache: 'no-store', ...init });
    } catch (cause) {
      throw new AuthError('UNAVAILABLE', `The server did not answer ${path}`, { cause });
    }
  }

  private async json<T>(response: Response): Promise<T> {
    if (!response.ok) throw new AuthError('UNAVAILABLE', `The server answered ${response.status}`);
    try {
      return (await response.json()) as T;
    } catch (cause) {
      throw new AuthError('UNAVAILABLE', 'The answer of the server is not JSON', { cause });
    }
  }
}
