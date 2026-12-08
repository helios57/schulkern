import { TestBed } from '@angular/core/testing';
import { AuthError, AuthService } from './auth.service';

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
});
