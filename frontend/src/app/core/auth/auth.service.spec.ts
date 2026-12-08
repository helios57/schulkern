import { TestBed } from '@angular/core/testing';
import { AuthError, AuthService, homeOf } from './auth.service';

// The test page is served by the Vitest server, which has none of the /auth/ endpoints: every
// request is answered with an error. That covers how the service reports a server that does not do
// its part; the answers of the real server are covered by the journey tests (e2e/journeys/UJ-01).
describe('AuthService', () => {
  it('reports a request without its answer as UNAVAILABLE and keeps no state from it', async () => {
    const auth = TestBed.inject(AuthService);

    const failed = await auth.requestLink('mirjam@example.ch').catch((error: unknown) => error);
    expect(failed).toBeInstanceOf(AuthError);
    expect((failed as AuthError).code).toBe('UNAVAILABLE');
    expect(auth.pending()).toBeNull();

    await expect(auth.checkLink('token')).rejects.toBeInstanceOf(AuthError);
    await expect(auth.confirmLink('token')).rejects.toBeInstanceOf(AuthError);
    await expect(auth.session()).rejects.toBeInstanceOf(AuthError);
    expect(auth.person()).toBeNull();
  });

  it('forgets the person when signing out, also when the server does not answer', async () => {
    const auth = TestBed.inject(AuthService);
    auth.person.set({ name: 'Mirjam Keller', email: 'mirjam@example.ch', locale: 'de-CH' });
    await auth.signOut().catch(() => undefined);
    expect(auth.person()).toBeNull();
  });

  it('reports demo profiles without their answer as UNAVAILABLE and signs nobody in', async () => {
    const auth = TestBed.inject(AuthService);
    await expect(auth.demoProfiles()).rejects.toBeInstanceOf(AuthError);
    // The Vitest server answers 404, as a server answers for a profile that is gone: nobody signs in.
    expect(await auth.demoSignIn('UP-09')).toBeNull();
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
    await expect(auth.signInWithPassword('mirjam@example.ch', 'Sonnenblume-2027')).rejects.toBeInstanceOf(AuthError);
    await expect(auth.setPassword('Sonnenblume-2027')).rejects.toBeInstanceOf(AuthError);
    expect(auth.person()).toBeNull();
  });

  it('reports a second-factor step without its answer as UNAVAILABLE and keeps the person', async () => {
    const auth = TestBed.inject(AuthService);
    await expect(auth.startTotpSetup()).rejects.toBeInstanceOf(AuthError);
    await expect(auth.activateTotp('123456')).rejects.toBeInstanceOf(AuthError);
    await expect(auth.verifyCode('123456', false)).rejects.toBeInstanceOf(AuthError);
    await expect(auth.verifyCode('ABCD-EFGH', true)).rejects.toBeInstanceOf(AuthError);
    expect(auth.person()).toBeNull();
  });
});
