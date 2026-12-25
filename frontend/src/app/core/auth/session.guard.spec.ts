import { TestBed } from '@angular/core/testing';
import { RedirectCommand, UrlTree, provideRouter } from '@angular/router';
import { SessionEnd } from '../session-end';
import { AuthService, NoAnswer, Person, SESSION_WAIT_MS } from './auth.service';
import { sessionIn } from './session.guard';

const simon: Person = { id: 's1', name: 'Simon Roth', email: 'simon@example.ch', locale: 'de-CH', state: 'FULL' };

describe('sessionIn', () => {
  /** The way to a page of a full session, for the person of this page, with what the server answers. */
  const move = (answer: () => Promise<Response>, person: Person | null = simon) => {
    const fetched = vi.spyOn(window, 'fetch').mockImplementation(answer);
    TestBed.configureTestingModule({ providers: [provideRouter([])] });
    const auth = TestBed.inject(AuthService);
    auth.person.set(person);
    const guard = () =>
      TestBed.runInInjectionContext(() => sessionIn('FULL')({} as never, [], {} as never)) as Promise<
        boolean | UrlTree
      >;
    return { auth, guard, fetched };
  };
  const noNetwork = () => Promise.reject(new TypeError('Failed to fetch'));
  const status =
    (code: number, body: unknown = {}) =>
    () =>
      Promise.resolve(Response.json(body, { status: code }));
  afterEach(() => {
    vi.restoreAllMocks();
    vi.useRealTimers();
    sessionStorage.clear();
  });

  it('lets the person of this page move on when nobody answers, and still takes her for signed in', async () => {
    for (const answer of [noNetwork, status(502), status(503), status(504)]) {
      TestBed.resetTestingModule();
      const { auth, guard } = move(answer);
      await expect(guard()).resolves.toBe(true);
      expect(auth.person()).toEqual(simon);
    }
  });

  it('lets a paired tablet move between its pages', async () => {
    const tablet: Person = { id: 'device:1', name: 'Küchentablet', email: '', locale: 'de-CH', device: 'kitchen' };
    await expect(move(noNetwork, tablet).guard()).resolves.toBe(true);
  });

  it('holds everyone else without an answer', async () => {
    const others = [{ state: 'MFA_REQUIRED' as const }, { idle_minutes: 5 }];
    for (const person of [null, ...others.map((o) => ({ ...simon, ...o }))]) {
      TestBed.resetTestingModule();
      const { auth, guard } = move(noNetwork, person);
      await expect(guard()).rejects.toBeInstanceOf(NoAnswer);
      expect(auth.person()).toEqual(person);
    }
    TestBed.resetTestingModule();
    const { guard } = move(noNetwork);
    TestBed.inject(SessionEnd).end();
    await expect(guard()).rejects.toBeInstanceOf(NoAnswer);
  });

  it('opens the kept alarm where nobody answers, only in a page that this device has kept, and leaves the address', async () => {
    document.documentElement.setAttribute('data-kept', '');
    const to = await move(noNetwork, null).guard();
    document.documentElement.removeAttribute('data-kept');
    expect(to).toBeInstanceOf(RedirectCommand);
    const { redirectTo, navigationBehaviorOptions } = to as unknown as RedirectCommand;
    expect([String(redirectTo), navigationBehaviorOptions]).toEqual(['/standby', { skipLocationChange: true }]);
    TestBed.resetTestingModule();
    await expect(move(noNetwork, null).guard()).rejects.toBeInstanceOf(NoAnswer);
  });

  it('takes an answer for an answer: no session goes to the login page, a broken server lets nobody on', async () => {
    const ended = move(status(401));
    expect(String(await ended.guard())).toBe('/login');
    expect(ended.auth.person()).toBeNull();
    TestBed.resetTestingModule();
    const broken = move(status(500));
    await expect(broken.guard()).rejects.toThrow('500');
    expect(broken.auth.person()).toEqual(simon);
  });

  it('waits three seconds for a silent server, also for the renewal of the session, and without a limit for whoever cannot move on', async () => {
    vi.useFakeTimers();
    const silent = () => new Promise<Response>(() => undefined);
    for (const answer of [silent, (path: unknown) => (path === '/auth/session' ? status(401)() : silent())]) {
      TestBed.resetTestingModule();
      const { guard, fetched } = move(noNetwork);
      fetched.mockImplementation(answer);
      let went: unknown;
      void guard().then((to) => (went = to));
      await vi.advanceTimersByTimeAsync(SESSION_WAIT_MS - 1);
      expect(went).toBeUndefined();
      await vi.advanceTimersByTimeAsync(1);
      expect(went).toBe(true);
    }
    TestBed.resetTestingModule();
    const first = move(noNetwork, null);
    first.fetched.mockImplementation(silent);
    let settled = false;
    void first.guard().finally(() => (settled = true));
    await vi.advanceTimersByTimeAsync(SESSION_WAIT_MS * 3);
    expect(settled).toBe(false);
  });
});
