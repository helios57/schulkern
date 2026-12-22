import { DOCUMENT } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { AuthenticationError, ConnectionState, NG_GO_RPC_CLIENT, NgGoRpcClient, provideNgGoRpc } from 'nggorpc';
import { from, of } from 'rxjs';
import { Role, WhoAmIResponse } from '../../../gen/schulkern/core/v1/session';
import { AuthService } from '../auth/auth.service';
import { fakeDocument } from '../page-owner.testing';
import { RECONNECT_WAIT_MS, SessionStore } from './session.store';

/**
 * The NgGoRPC client of the app whose socket failed for want of a session and is never revived:
 * what a tab sees when it follows a leader tab that went away without a word. Its ticket callback
 * refuses (no session), and asking it to connect or reconnect changes nothing.
 */
class StuckClient extends NgGoRpcClient {
  asked = 0;
  constructor() {
    super({
      subprotocols: () => Promise.reject(new AuthenticationError('no session')),
    });
  }
  fail(): void {
    super.connect('ws://localhost/rpc');
  }
  override connect(): void {
    this.asked++;
  }
  override reconnect(): void {
    this.asked++;
  }
}

/** A client whose WhoAmI has an answer without a socket. */
class AnsweringClient extends NgGoRpcClient {
  constructor(private readonly answer: () => WhoAmIResponse) {
    super({ subprotocols: () => Promise.reject(new AuthenticationError('no socket in this test')) });
  }
  override connect(): void {}
  override createTransport(): ReturnType<NgGoRpcClient['createTransport']> {
    return { request: () => of(this.answer()) } as unknown as ReturnType<NgGoRpcClient['createTransport']>;
  }
}

/** WhoAmI as the server answers it for Mirjam (seed UP-01) on the fixtures' day. */
const mirjam: WhoAmIResponse = {
  userId: '0198',
  firstName: 'Mirjam',
  lastName: 'Keller',
  email: 'mirjam@example.ch',
  roles: [Role.ROLE_GUARDIAN],
  features: [],
  today: { year: 2027, month: 1, day: 11 },
  appearance: undefined,
  locale: 'de-CH',
  env: 'development',
  build: 'dev',
  appearanceVersion: 0n,
  device: '',
  gradeLabels: [],
};

describe('SessionStore', () => {
  it('derives the name and the view from WhoAmI, and keeps the chosen view only for a role the person has', () => {
    TestBed.configureTestingModule({ providers: [provideRouter([]), provideNgGoRpc(), SessionStore] });
    const store = TestBed.inject(SessionStore);
    expect(store.name()).toBe('');
    expect(store.view()).toBe(Role.ROLE_UNSPECIFIED);

    store.me.set({ ...mirjam, roles: [Role.ROLE_GUARDIAN, Role.ROLE_TEACHER] });
    expect(store.name()).toBe('Mirjam Keller');
    // She starts in her work at the school, not as a guardian (UJ-11.S5).
    expect(store.view()).toBe(Role.ROLE_TEACHER);
    store.choose(Role.ROLE_GUARDIAN);
    expect(store.view()).toBe(Role.ROLE_GUARDIAN);
    // The roles changed (signed in again): a view the person no longer has falls back to the first.
    store.me.set({ ...mirjam, roles: [Role.ROLE_TEACHER] });
    expect(store.view()).toBe(Role.ROLE_TEACHER);
    // The tab keeps the choice for her account alone.
    expect(sessionStorage.getItem('schulkern.view')).toBe(`${mirjam.userId}:${Role.ROLE_GUARDIAN}`);
    sessionStorage.removeItem('schulkern.view');
    expect(store.connection.isConnected()).toBe(false);
  });

  it('loads the page anew for another person in the same tab, never for the same one', async () => {
    const answers = [mirjam, mirjam, { ...mirjam, userId: '0199', firstName: 'Petra' }];
    const page = { opened: [] as string[] };
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        { provide: NG_GO_RPC_CLIENT, useValue: new AnsweringClient(() => answers.shift()!) },
        { provide: DOCUMENT, useValue: fakeDocument(page) },
        SessionStore,
      ],
    });
    const store = TestBed.inject(SessionStore);
    await expect(store.start()).resolves.toBe(true);
    await expect(store.start()).resolves.toBe(true);
    expect(page.opened).toEqual([]);
    let done = false;
    void store.start().then(() => (done = true));
    for (let i = 0; i < 30; i++) await Promise.resolve();
    expect(page.opened).toEqual(['/']);
    expect(done).toBe(false);
    expect(store.name()).toBe('Mirjam Keller');
  });

  it('gives up on a shared socket that stays in auth_failed after asking it to reconnect', async () => {
    vi.useFakeTimers();
    try {
      const client = new StuckClient();
      TestBed.configureTestingModule({
        providers: [
          provideRouter([{ path: 'login', children: [] }]),
          { provide: NG_GO_RPC_CLIENT, useValue: client },
          SessionStore,
        ],
      });
      const store = TestBed.inject(SessionStore);
      client.fail();
      await vi.advanceTimersByTimeAsync(0);
      expect(client.connectionState()).toBe(ConnectionState.AuthFailed);

      let done: boolean | undefined;
      void store.start().then((ok) => (done = ok));
      await vi.advanceTimersByTimeAsync(RECONNECT_WAIT_MS - 1);
      expect(done).toBeUndefined();
      await vi.advanceTimersByTimeAsync(1);
      expect(done).toBe(false);
      expect(store.me()).toBeNull();
      // start() asked to connect (the socket is not up) and once more to reconnect, then gave up.
      expect(client.asked).toBe(2);
      expect(client.connectionState()).toBe(ConnectionState.AuthFailed);
      // The refused socket sent the tab to the login page.
      expect(TestBed.inject(Router).url).toBe('/login');
    } finally {
      vi.useRealTimers();
    }
  });

  it('signs out at once while the connection sleeps, and ends the session of the connection as soon as it answers', async () => {
    const asked: string[] = [];
    let list: (answer: unknown) => void = () => undefined;
    class SleepingClient extends AnsweringClient {
      override createTransport(): ReturnType<NgGoRpcClient['createTransport']> {
        return {
          request: (_: unknown, method: { name: string }, message: { sessionId?: string }) => {
            asked.push(`${method.name} ${message.sessionId ?? ''}`.trim());
            return method.name === 'ListSessions' ? from(new Promise((resolve) => (list = resolve))) : of({});
          },
        } as unknown as ReturnType<NgGoRpcClient['createTransport']>;
      }
    }
    const client = new SleepingClient(() => mirjam);
    TestBed.configureTestingModule({
      providers: [SessionStore, provideRouter([]), { provide: NG_GO_RPC_CLIENT, useValue: client }],
    });
    const store = TestBed.inject(SessionStore);
    Object.assign(store, { connection: { isConnected: () => true } });
    const fetched = vi.spyOn(window, 'fetch').mockResolvedValue(new Response(null, { status: 204 }));
    try {
      expect(await store.signOut()).toBe(false);
      expect(fetched.mock.calls.map(([path, init]) => [path, init?.keepalive])).toEqual([['/auth/logout', true]]);
      expect(asked).toEqual(['ListSessions']);
      list({
        sessions: [
          { id: 'newer', current: false },
          { id: 'of-the-connection', current: true },
        ],
      });
      await vi.waitUntil(() => asked.length > 1);
      expect(asked).toEqual(['ListSessions', 'EndSession of-the-connection']);

      // She signed in again before the answer came: the new session stays.
      await store.signOut();
      TestBed.inject(AuthService).person.set({ name: 'Mirjam Keller', email: mirjam.email, locale: 'de-CH' });
      list({ sessions: [{ id: 'new', current: true }] });
      for (let i = 0; i < 20; i++) await Promise.resolve();
      expect(asked).toHaveLength(3);
    } finally {
      fetched.mockRestore();
    }
  });
});
