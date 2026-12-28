import { DOCUMENT, inject, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import {
  AuthenticationError,
  ConnectionState,
  GrpcError,
  GrpcStatus,
  NG_GO_RPC_CLIENT,
  NgGoRpcClient,
  provideNgGoRpc,
} from 'nggorpc';
import { MultiTabRpcClient } from 'nggorpc/multi-tab';
import { NEVER, Observable, Subject, of, throwError } from 'rxjs';
import { Role, WhoAmIResponse } from '../../../gen/schulkern/core/v1/session';
import { fakeDocument } from '../page-owner.testing';
import { SessionEnd } from '../session-end';
import { LossSheet } from '../shell/loss.sheet';
import { PROBE_MS, RECONNECT_WAIT_MS, SessionStore } from './session.store';

/**
 * The NgGoRPC client of the app whose socket failed for want of a session and is never revived:
 * what a tab sees when it follows a leader tab that went away without a word. Its ticket callback
 * refuses (no session), and asking it to connect or reconnect changes nothing.
 */
class StuckClient extends NgGoRpcClient {
  asked = 0;
  constructor() {
    super({ subprotocols: () => Promise.reject(new AuthenticationError('no session')) });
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
  yearReports: false,
  weekPlans: false,
  chores: false,
  studyTimeName: '',
  roleNames: [],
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

  it('asks WhoAmI once per navigation, however many guards and resolvers need it, and keeps her start page', async () => {
    let asked = 0;
    const client = new AnsweringClient(() => (asked++, { ...mirjam, features: ['epochs'] }));
    const guard = async () => (await inject(SessionStore).start()) || true;
    TestBed.configureTestingModule({
      providers: [
        provideRouter([
          { path: '**', canMatch: [guard], resolve: { me: () => inject(SessionStore).ready() }, children: [] },
        ]),
        { provide: NG_GO_RPC_CLIENT, useValue: client },
        SessionStore,
      ],
    });
    const router = TestBed.inject(Router);
    await router.navigateByUrl('/one');
    expect(asked).toBe(1);
    await router.navigateByUrl('/two');
    expect(asked).toBe(2);
    // Outside a navigation it asks.
    await TestBed.inject(SessionStore).ready();
    expect(asked).toBe(3);
    expect(localStorage.getItem('sk.start')).toBe('week');
    localStorage.removeItem('sk.start');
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

  describe('when the network is back', () => {
    beforeEach(() => vi.useFakeTimers());
    afterEach(() => vi.useRealTimers());

    /** A page whose socket is in a state, in a tab with a role; `answer` is what comes back over the socket, nothing at all by default. */
    const page = (state: ConnectionState, role = 'leader', answer: Observable<unknown> = NEVER) => {
      const asked = { reconnects: 0, probes: 0 };
      const connectionState = signal(state);
      const states = new Subject<ConnectionState>();
      const client = {
        connectionState,
        connectionState$: states,
        authFailure$: NEVER,
        lastError: signal(null),
        reconnectAttempt: signal(0),
        isConnected: () => connectionState() === ConnectionState.Connected,
        createTransport: () => ({ request: () => (asked.probes++, answer) }),
        reconnect: () => {
          asked.reconnects++;
          connectionState.set(ConnectionState.Reconnecting);
        },
      };
      TestBed.configureTestingModule({
        providers: [
          provideRouter([]),
          { provide: NG_GO_RPC_CLIENT, useValue: client },
          { provide: MultiTabRpcClient, useValue: { role: () => role } },
          SessionStore,
        ],
      });
      return { store: TestBed.inject(SessionStore), asked, connectionState, states };
    };
    const fire = (type: string) => window.dispatchEvent(new Event(type));

    it('connects at once while the socket is being restored, and not when the server refused the session', async () => {
      const { asked } = page(ConnectionState.Reconnecting);
      fire('online');
      expect(asked.reconnects).toBe(1);
      TestBed.resetTestingModule();
      const refused = page(ConnectionState.AuthFailed);
      fire('online');
      await vi.advanceTimersByTimeAsync(PROBE_MS);
      expect(refused.asked).toEqual({ reconnects: 0, probes: 0 });
    });

    it('never cuts a socket that answers, not even with a refusal', async () => {
      for (const answer of [of({}), throwError(() => new GrpcError(GrpcStatus.INTERNAL, 'no'))]) {
        TestBed.resetTestingModule();
        const { store, asked } = page(ConnectionState.Connected, 'leader', answer);
        fire('offline');
        expect([store.lost(), store.connected()]).toEqual([true, false]);
        fire('online');
        await vi.advanceTimersByTimeAsync(PROBE_MS);
        expect(asked).toEqual({ reconnects: 0, probes: 1 });
        expect([store.lost(), store.connected()]).toEqual([false, true]);
      }
    });

    it('opens a socket anew that looks alive and says nothing, and sends nothing over it meanwhile', async () => {
      const { store, asked } = page(ConnectionState.Connected);
      fire('offline');
      fire('online');
      await vi.advanceTimersByTimeAsync(PROBE_MS - 1);
      expect([asked.reconnects, store.connected()]).toEqual([0, false]);
      await vi.advanceTimersByTimeAsync(1);
      expect([asked.reconnects, store.connected(), store.lost()]).toEqual([1, false, true]);
    });

    it('leaves a socket that is being restored to the tab that holds it, and asks that tab when nothing comes back', async () => {
      const restored = page(ConnectionState.Reconnecting, 'follower');
      fire('online');
      await vi.advanceTimersByTimeAsync(PROBE_MS);
      expect(restored.asked.reconnects).toBe(0);
      TestBed.resetTestingModule();
      const { store, asked, connectionState, states } = page(ConnectionState.Connected, 'follower');
      connectionState.set(ConnectionState.Connected);
      fire('online');
      await vi.advanceTimersByTimeAsync(PROBE_MS);
      expect(asked.reconnects).toBe(1);
      // The picture of the other tab's socket is still the old one.
      connectionState.set(ConnectionState.Connected);
      expect([store.connected(), store.lost()]).toEqual([false, true]);
      states.next(ConnectionState.Reconnecting);
      states.next(ConnectionState.Connected);
      expect([store.connected(), store.lost()]).toEqual([true, false]);
    });

    it('believes a socket that answers more than the device', async () => {
      const online = vi.spyOn(navigator, 'onLine', 'get').mockReturnValue(false);
      const { store } = page(ConnectionState.Connected, 'leader', of({}));
      expect(store.connected()).toBe(false);
      document.dispatchEvent(new Event('visibilitychange'));
      await vi.advanceTimersByTimeAsync(0);
      expect(store.connected()).toBe(true);
      online.mockRestore();
    });

    it('asks a silent socket as soon as the page is seen again, and does not say meanwhile that it is lost', async () => {
      const { store, asked } = page(ConnectionState.Connected);
      document.dispatchEvent(new Event('visibilitychange'));
      expect([asked.probes, store.lost()]).toEqual([1, false]);
      await vi.advanceTimersByTimeAsync(PROBE_MS);
      expect(asked.reconnects).toBe(1);
    });
  });

  it('takes no late WhoAmI for a new session once she has signed out', async () => {
    let answer: (me: WhoAmIResponse) => void = () => undefined;
    class SlowClient extends AnsweringClient {
      override createTransport(): ReturnType<NgGoRpcClient['createTransport']> {
        const asked = new Observable<WhoAmIResponse>((out) => {
          answer = (me) => (out.next(me), out.complete());
        });
        return { request: () => asked } as unknown as ReturnType<NgGoRpcClient['createTransport']>;
      }
    }
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        { provide: NG_GO_RPC_CLIENT, useValue: new SlowClient(() => mirjam) },
        { provide: DOCUMENT, useValue: fakeDocument({ opened: [] }) },
        SessionStore,
      ],
    });
    const store = TestBed.inject(SessionStore);
    const started = store.start();
    await TestBed.inject(SessionEnd).end('ended');
    answer(mirjam);
    await expect(started).resolves.toBe(false);
    expect([store.me(), TestBed.inject(SessionEnd).ended]).toEqual([null, true]);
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

  it('leaves what waits to the person whose session the server ended, and nothing to a tablet that was revoked', () => {
    for (const [device, reason] of [
      ['', 'ended'],
      ['kitchen', 'left'],
    ] as const) {
      TestBed.resetTestingModule();
      const client = new AnsweringClient(() => mirjam);
      const failure = new Subject<Error>();
      Object.defineProperty(client, 'authFailure$', { value: failure });
      TestBed.configureTestingModule({
        providers: [
          provideRouter([
            { path: 'login', children: [] },
            { path: 'device', children: [] },
          ]),
          { provide: NG_GO_RPC_CLIENT, useValue: client },
          SessionStore,
        ],
      });
      TestBed.inject(SessionStore).me.set({ ...mirjam, device });
      const ends: string[] = [];
      TestBed.inject(SessionEnd).keep({ waiting: () => 1, end: async (why) => void ends.push(why) }, LossSheet);
      failure.next(new Error('1008'));
      expect(ends).toEqual([reason]);
    }
  });
});
