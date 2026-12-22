// A pass control of ci/selftest.sh, not product code: the kind of service slices K2 and K3 write.
// The text gate, the colour gate, ESLint and Prettier must pass it untouched; it is never compiled.
import { Injectable, computed, inject } from '@angular/core';
import { ConnectionState, NgGoRpcClient } from 'nggorpc';
import { PageOwner } from '../core/page-owner';

/** A refused call: the gRPC status name, and a message for the log, never for a person. */
export class RpcError extends Error {
  constructor(
    readonly code: string,
    message: string,
    options?: ErrorOptions,
  ) {
    super(message, options);
    this.name = 'RpcError';
  }
}

/** The session ended: the page goes back to the login. */
export class SessionExpiredError extends Error {}

export interface LinkSent {
  /** The server's instant (Europe/Zurich wall-clock as an RFC 3339 string on the wire). */
  at: Date;
}

const JSON_HEADERS = { 'Content-Type': 'application/json; charset=utf-8', Accept: 'application/json' };
const TICKET_PREFIX = 'nggorpc.ticket.';

@Injectable({ providedIn: 'root' })
export class AuthService {
  private readonly client = inject(NgGoRpcClient);
  private readonly owner = inject(PageOwner);

  /** Whether the socket is open; the login page says so when it is not. */
  readonly online = computed(() => this.client.connectionState() === ConnectionState.Connected);

  /**
   * POST /auth/magic-link: the server mails a single-use link. The answer never says whether the
   * address belongs to somebody.
   */
  async requestLink(email: string, locale: string): Promise<LinkSent> {
    let response: Response;
    try {
      response = await this.owner.fetch('/auth/magic-link', {
        method: 'POST',
        headers: { ...JSON_HEADERS, 'Accept-Language': locale },
        body: JSON.stringify({ email }),
      });
    } catch (cause) {
      throw new RpcError('UNAVAILABLE', 'The server did not answer the request for a login link', { cause });
    }
    if (response.status === 429) throw new RpcError('RESOURCE_EXHAUSTED', 'Too many requests for a login link');
    if (!response.ok) {
      throw new RpcError('INTERNAL', `The server answered ${response.status} to the request for a login link`);
    }
    const answer = (await response.json()) as { sent_at: string };
    return { at: new Date(answer.sent_at) };
  }

  /** The single-use ticket the socket is opened with, as the subprotocol the server expects. */
  async ticket(): Promise<string[]> {
    const response = await this.owner.fetch('/auth/ws-ticket', { method: 'POST' });
    if (response.status === 401) throw new SessionExpiredError('No session: sign in again');
    if (!response.ok) throw new RpcError('UNAVAILABLE', `No ticket: the server answered ${response.status}`);
    const { ticket } = (await response.json()) as { ticket: string };
    return ['nggorpc.v1', TICKET_PREFIX + ticket];
  }

  /** Ends the session on the server and closes the socket, whatever the server answers. */
  async signOut(): Promise<void> {
    try {
      await this.owner.fetch('/auth/logout', { method: 'POST' });
    } catch (error) {
      console.warn('Signing out did not reach the server', error);
    } finally {
      this.client.disconnect();
    }
  }
}
