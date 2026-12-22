import { ErrorHandler } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { NavigationError, Router, UrlTree, provideRouter } from '@angular/router';
import { NavigationNote } from '../navigation-note';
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

  it('holds everyone else without an answer', async () => {
    for (const person of [null, { ...simon, state: 'MFA_REQUIRED' as const }, { ...simon, idle_minutes: 5 }]) {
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

  it('takes an answer for an answer: no session goes to the login page, a broken server lets nobody on', async () => {
    const ended = move(status(401));
    expect(String(await ended.guard())).toBe('/login');
    expect(ended.auth.person()).toBeNull();
    TestBed.resetTestingModule();
    const broken = move(status(500));
    await expect(broken.guard()).rejects.toThrow('500');
    expect(broken.auth.person()).toEqual(simon);
  });

  it('waits three seconds for a silent server, and never cuts the renewal of the session', async () => {
    vi.useFakeTimers();
    const silent = (signal?: AbortSignal | null) =>
      new Promise<Response>((_, reject) =>
        signal?.addEventListener('abort', () => reject(new DOMException('', 'AbortError'))),
      );
    const { guard, fetched } = move(noNetwork);
    fetched.mockImplementation((_, init) => silent(init?.signal));
    let went: unknown;
    void guard().then((to) => (went = to));
    await vi.advanceTimersByTimeAsync(SESSION_WAIT_MS - 1);
    expect(went).toBeUndefined();
    await vi.advanceTimersByTimeAsync(1);
    expect(went).toBe(true);

    went = undefined;
    fetched.mockImplementation((path, init) => (path === '/auth/session' ? status(401)() : silent(init?.signal)));
    void guard().then((to) => (went = to));
    await vi.advanceTimersByTimeAsync(SESSION_WAIT_MS * 3);
    expect(went).toBeUndefined();
  });

  it('says why a page did not open, takes it back with the next try, and still reports a defect', async () => {
    const handled: unknown[] = [];
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        { provide: ErrorHandler, useValue: { handleError: (e: unknown) => handled.push(e) } },
      ],
    });
    const why = TestBed.inject(NavigationNote);
    const failed = (error: unknown) => why.failed(new NavigationError(1, '/health', error));
    failed(new NoAnswer('/auth/session'));
    expect(why.note()).toBe('offline');
    failed(new TypeError('Failed to fetch dynamically imported module: http://localhost/chunk-A.js'));
    expect(why.note()).toBe('failed');
    expect(handled).toEqual([]);
    await TestBed.inject(Router).navigateByUrl('/');
    expect(why.note()).toBe('');
    const defect = new Error('x is undefined');
    failed(defect);
    expect([why.note(), handled]).toEqual(['failed', [defect]]);
    window.dispatchEvent(new Event('online'));
    expect(why.note()).toBe('');
  });
});
