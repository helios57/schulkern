import { DOCUMENT } from '@angular/common';
import { EnvironmentInjector, createEnvironmentInjector, runInInjectionContext } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { AuthenticationError, NG_GO_RPC_CLIENT, NgGoRpcClient } from 'nggorpc';
import { AuthService, Person } from '../auth/auth.service';
import { PageOwner } from '../page-owner';
import { SessionEnd } from '../session-end';
import { LossSheet } from '../shell/loss.sheet';
import { ticketSubprotocols } from './rpc';
import { SessionStore } from './session.store';
import { USED_EVERY_MS, watchSharedTablet } from './shared-tablet';

const thomas: Person = { name: 'Thomas Meier', email: 'thomas@example.ch', locale: 'de-CH', state: 'FULL' };
const answer = (status: number, body: object) =>
  Promise.resolve({ status, ok: status < 400, json: () => Promise.resolve(body) } as unknown as Response);

/** The server's answers by path, and which paths were asked. */
function server(answers: Record<string, () => Promise<Response>>) {
  const asked: string[] = [];
  vi.stubGlobal('fetch', (path: string) => {
    asked.push(path);
    return answers[path]();
  });
  return asked;
}

/** The document of the browser, but its location only notes where it was sent. */
function page() {
  const went: string[] = [];
  const location = { assign: (to: string) => went.push(to), protocol: 'http:', host: 'localhost' };
  const fake = new Proxy(document, {
    get: (real, name) => {
      if (name === 'location') return location;
      const value: unknown = Reflect.get(real, name, real);
      return typeof value === 'function' ? value.bind(real) : value;
    },
  });
  return { document: fake, went };
}

describe('a person on a shared tablet', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('tells the server of her use, not more often than needed, and leaves once the session is the tablet’s', async () => {
    vi.useFakeTimers();
    try {
      let body: object = { ...thomas, idle_minutes: 15 };
      const asked = server({ '/auth/refresh': () => answer(200, body) });
      const { document, went } = page();
      const injector = createEnvironmentInjector(
        [{ provide: DOCUMENT, useValue: document }],
        TestBed.inject(EnvironmentInjector),
      );
      TestBed.inject(AuthService).person.set({ ...thomas, idle_minutes: 15 });
      expect(runInInjectionContext(injector, watchSharedTablet)).toBeDefined();
      for (const type of ['pointerdown', 'keydown', 'pointerdown']) document.dispatchEvent(new Event(type));
      await vi.advanceTimersByTimeAsync(0);
      expect(asked).toEqual(['/auth/refresh']);
      expect(went).toEqual([]);
      body = { name: 'Küchentablet', locale: 'de-CH', device: 'kitchen' };
      await vi.advanceTimersByTimeAsync(USED_EVERY_MS);
      document.dispatchEvent(new Event('pointerdown'));
      await vi.advanceTimersByTimeAsync(0);
      expect(went).toEqual(['/']);
      injector.destroy();
    } finally {
      vi.useRealTimers();
    }
  });

  it('leaves her own device alone', () => {
    const { document } = page();
    const injector = createEnvironmentInjector(
      [{ provide: DOCUMENT, useValue: document }],
      TestBed.inject(EnvironmentInjector),
    );
    TestBed.inject(AuthService).person.set(thomas);
    expect(runInInjectionContext(injector, watchSharedTablet)).toBeUndefined();
  });

  it('takes no ticket of the other kind: a person’s page is signed out when the browser is the tablet again', async () => {
    let device = 'kitchen';
    server({ '/auth/ws-ticket': () => answer(200, { ticket: 't', device }) });
    await expect(ticketSubprotocols(TestBed.inject(PageOwner))).rejects.toBeInstanceOf(AuthenticationError);
    await expect(ticketSubprotocols(TestBed.inject(PageOwner), true)).resolves.toEqual([
      'nggorpc.v1',
      'nggorpc.ticket.t',
    ]);
    device = '';
    await expect(ticketSubprotocols(TestBed.inject(PageOwner), true)).rejects.toBeInstanceOf(AuthenticationError);
  });

  it('loads the page anew when her session was ended, so nothing she saw stays', async () => {
    const { document, went } = page();
    const client = new NgGoRpcClient({ subprotocols: () => Promise.reject(new AuthenticationError('no session')) });
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        { provide: DOCUMENT, useValue: document },
        { provide: NG_GO_RPC_CLIENT, useValue: client },
      ],
    });
    TestBed.inject(AuthService).person.set({ ...thomas, idle_minutes: 15 });
    const injector = createEnvironmentInjector([SessionStore], TestBed.inject(EnvironmentInjector));
    injector.get(SessionStore);
    client.connect('ws://localhost/rpc');
    await vi.waitFor(() => expect(went).toEqual(['/']));
  });

  it('keeps what she entered without a network when her time is over: no new page, but the login page', async () => {
    const { document, went } = page();
    const injector = createEnvironmentInjector(
      [{ provide: DOCUMENT, useValue: document }],
      TestBed.inject(EnvironmentInjector),
    );
    const ends: string[] = [];
    TestBed.inject(SessionEnd).keep({ waiting: () => 2, end: async (reason) => void ends.push(reason) }, LossSheet);
    const opened = vi.spyOn(TestBed.inject(Router), 'navigateByUrl').mockResolvedValue(true);
    TestBed.inject(AuthService).person.set({ ...thomas, idle_minutes: 15 });
    runInInjectionContext(injector, watchSharedTablet)!();
    expect(ends).toEqual(['ended']);
    expect(opened).toHaveBeenCalledWith('/login', { state: { ended: true } });
    expect(went).toEqual([]);
    injector.destroy();
  });

  it('tries again when the server cannot answer, and only a refusal ends the session', async () => {
    let status = 503;
    server({ '/auth/ws-ticket': () => answer(401, {}), '/auth/refresh': () => answer(status, {}) });
    const refused = ticketSubprotocols(TestBed.inject(PageOwner));
    await expect(refused).rejects.not.toBeInstanceOf(AuthenticationError);
    status = 401;
    await expect(ticketSubprotocols(TestBed.inject(PageOwner))).rejects.toBeInstanceOf(AuthenticationError);
  });
});
