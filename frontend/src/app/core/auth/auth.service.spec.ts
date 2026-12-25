import { DOCUMENT } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { PageOwner } from '../page-owner';
import { fakeDocument } from '../page-owner.testing';
import { SessionEnd } from '../session-end';
import { AuthError, AuthService, NoAnswer, homeOf } from './auth.service';
import { Passkeys } from './passkeys';
import { SignIn } from './sign-in';

// The test page is served by the Vitest server, which has none of the /auth/ endpoints: every
// request is answered with an error. That covers how the service reports a server that does not do
// its part; the answers of the real server are covered by the journey tests (e2e/journeys/UJ-01).
describe('AuthService', () => {
  it('reports a request without its answer as UNAVAILABLE and keeps no state from it', async () => {
    const auth = TestBed.inject(AuthService);
    const signIn = TestBed.inject(SignIn);

    const failed = await signIn.requestLink('mirjam@example.ch').catch((error: unknown) => error);
    expect(failed).toBeInstanceOf(AuthError);
    expect((failed as AuthError).code).toBe('UNAVAILABLE');
    expect(auth.pending()).toBeNull();

    await expect(signIn.checkLink('token')).rejects.toBeInstanceOf(AuthError);
    await expect(signIn.confirmLink('token')).rejects.toBeInstanceOf(AuthError);
    await expect(auth.session()).rejects.toBeInstanceOf(AuthError);
    expect(auth.person()).toBeNull();
  });

  it('forgets the person when signing out, also when the server does not answer', async () => {
    TestBed.configureTestingModule({ providers: [{ provide: DOCUMENT, useValue: fakeDocument({ opened: [] }) }] });
    const fetched = vi.spyOn(window, 'fetch').mockRejectedValue(new TypeError('Failed to fetch'));
    const warned = vi.spyOn(console, 'warn').mockImplementation(() => undefined);
    const auth = TestBed.inject(AuthService);
    auth.person.set({ name: 'Mirjam Keller', email: 'mirjam@example.ch', locale: 'de-CH' });
    await expect(auth.signOut()).resolves.toBe(false);
    expect(auth.person()).toBeNull();
    expect(auth.movesOn('FULL')).toBe(false);
    fetched.mockRestore();
    warned.mockRestore();
  });

  it('takes no late answer about the session for a new one once she has signed out', async () => {
    TestBed.configureTestingModule({ providers: [{ provide: DOCUMENT, useValue: fakeDocument({ opened: [] }) }] });
    const mirjam = { id: 'mirjam', name: 'Mirjam Keller', email: 'mirjam@example.ch', locale: 'de-CH', state: 'FULL' };
    let answer: (response: Response) => void = () => undefined;
    const fetched = vi.spyOn(window, 'fetch').mockImplementation(async (path) => {
      if (path === '/auth/session') return new Promise<Response>((resolve) => (answer = resolve));
      return new Response(null, { status: 204 });
    });
    const auth = TestBed.inject(AuthService);
    auth.person.set(mirjam as never);
    const late = auth.session();
    await auth.signOut();
    answer(Response.json(mirjam));
    await expect(late).resolves.toBeNull();
    expect([auth.person(), TestBed.inject(SessionEnd).ended]).toEqual([null, true]);
    fetched.mockRestore();
  });

  it('asks for the session of the first navigation ahead, once, and meets its error there', async () => {
    TestBed.configureTestingModule({ providers: [{ provide: DOCUMENT, useValue: fakeDocument({ opened: [] }) }] });
    const mirjam = { id: 'mirjam', name: 'Mirjam Keller', email: 'mirjam@example.ch', locale: 'de-CH', state: 'FULL' };
    const asked: unknown[] = [];
    let away = false;
    const fetched = vi.spyOn(window, 'fetch').mockImplementation(async (path) => {
      asked.push(path);
      if (away) throw new TypeError('no network');
      return Response.json(mirjam);
    });
    const auth = TestBed.inject(AuthService);
    auth.ahead();
    await expect(auth.session()).resolves.toMatchObject({ id: 'mirjam' });
    expect(asked).toEqual(['/auth/session']);
    await auth.session();
    expect(asked).toHaveLength(2);
    away = true;
    auth.ahead();
    await expect(auth.session()).rejects.toBeInstanceOf(NoAnswer);
    fetched.mockRestore();
  });

  it('moves nobody on while a sign-out is due, in no tab', () => {
    const stored = new Map<string, string>();
    TestBed.configureTestingModule({
      providers: [{ provide: DOCUMENT, useValue: fakeDocument({ opened: [], stored }) }],
    });
    const auth = TestBed.inject(AuthService);
    auth.person.set({ id: 'mirjam', name: 'Mirjam Keller', email: 'mirjam@example.ch', locale: 'de-CH' });
    expect(auth.movesOn('FULL')).toBe(true);
    stored.set('schulkern.sign-out', 'mirjam');
    expect(auth.movesOn('FULL')).toBe(false);
  });

  it('reports demo profiles without their answer as UNAVAILABLE and signs nobody in', async () => {
    const auth = TestBed.inject(AuthService);
    const signIn = TestBed.inject(SignIn);
    await expect(signIn.demoProfiles()).rejects.toBeInstanceOf(AuthError);
    // The Vitest server answers 404, as a server answers for a profile that is gone: nobody signs in.
    expect(await signIn.demoSignIn('UP-09')).toBeNull();
    expect(auth.person()).toBeNull();
  });

  it('sends each session state to its own page', () => {
    const person = { name: 'Lukas Meier', email: 'lukas.meier@example.ch', locale: 'de-CH' };
    expect(homeOf({ ...person, state: 'MFA_SETUP_REQUIRED' })).toBe('/account/second-factor');
    expect(homeOf({ ...person, state: 'MFA_REQUIRED' })).toBe('/login/totp');
    expect(homeOf({ ...person, state: 'FULL' })).toBe('/');
    expect(homeOf(person)).toBe('/');
  });

  it('reports a password step without its answer as UNAVAILABLE and signs nobody in', async () => {
    const auth = TestBed.inject(AuthService);
    const signIn = TestBed.inject(SignIn);
    await expect(signIn.signInWithPassword('mirjam@example.ch', 'Sonnenblume-2027')).rejects.toBeInstanceOf(AuthError);
    await expect(signIn.setPassword('Sonnenblume-2027')).rejects.toBeInstanceOf(AuthError);
    expect(auth.person()).toBeNull();
  });

  it('reports a second-factor step without its answer as UNAVAILABLE and keeps the person', async () => {
    const auth = TestBed.inject(AuthService);
    const signIn = TestBed.inject(SignIn);
    await expect(signIn.startTotpSetup()).rejects.toBeInstanceOf(AuthError);
    await expect(signIn.activateTotp('123456')).rejects.toBeInstanceOf(AuthError);
    await expect(signIn.verifyCode('123456', false)).rejects.toBeInstanceOf(AuthError);
    await expect(signIn.verifyCode('ABCD-EFGH', true)).rejects.toBeInstanceOf(AuthError);
    expect(auth.person()).toBeNull();
  });

  // The cookies became Sandra's while Mirjam's page was open: whichever answer says so first, the page is loaded anew and nothing goes on.
  describe('on the page of another person', () => {
    const sandra = { id: 'sandra', name: 'Sandra Wyss', email: 'sandra@example.ch', locale: 'de-CH', state: 'FULL' };
    const asked: Record<string, (auth: AuthService) => Promise<unknown>> = {
      'the session': (auth) => auth.session(),
      'the use of a shared tablet': (auth) => auth.stillSignedIn(),
      'a code of the authenticator app': () => TestBed.inject(SignIn).stepUp('123456', false),
      'a sign-in': () => TestBed.inject(SignIn).signInWithPassword('sandra@example.ch', 'x'),
      'a passkey': () => {
        const passkeys = TestBed.inject(Passkeys);
        Object.assign(passkeys, { use: async () => ({ ok: true, person: sandra }) });
        return passkeys.verify();
      },
    };
    for (const [name, ask] of Object.entries(asked)) {
      it(`${name}: the page is loaded anew, and nobody gets an answer`, async () => {
        const page = { opened: [] as string[] };
        TestBed.configureTestingModule({
          providers: [provideRouter([]), { provide: DOCUMENT, useValue: fakeDocument(page) }],
        });
        TestBed.inject(PageOwner).claim('mirjam');
        const fetched = vi.spyOn(window, 'fetch').mockImplementation(async () => Response.json(sandra));
        try {
          let answered = false;
          const settled = () => (answered = true);
          void ask(TestBed.inject(AuthService)).then(settled, settled);
          await vi.waitUntil(() => page.opened.length > 0 || answered);
          expect(page.opened).toEqual(['/']);
          for (let i = 0; i < 10; i++) await Promise.resolve();
          expect(answered).toBe(false);
          expect(TestBed.inject(AuthService).person()).toBeNull();
        } finally {
          fetched.mockRestore();
          sessionStorage.clear();
        }
      });
    }
  });
});
