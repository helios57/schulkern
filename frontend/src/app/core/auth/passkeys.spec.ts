import { DOCUMENT } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { AuthError, AuthService, Person } from './auth.service';
import { Passkeys } from './passkeys';

/** The order of the requests, and what the device answered them with. */
type Step = [path: string, body: unknown];

describe('Passkeys', () => {
  const person: Person = { name: 'Mirjam Keller', email: 'mirjam@example.ch', locale: 'de-CH', state: 'FULL' };
  const credential = { toJSON: () => ({ id: 'key' }) };
  const begun = { options: { publicKey: { challenge: 'c' } }, token: 'T' };
  const answer = (status: number, body: unknown) => new Response(JSON.stringify(body), { status });

  /** A browser whose device answers with device(), and a server that answers with the given responses in turn. */
  function setUp(responses: Response[], device: () => unknown = () => credential, hostname = 'schule.example.ch') {
    const steps: Step[] = [];
    const asked: unknown[] = [];
    const prompt = async (options: unknown) => {
      asked.push(options);
      return device();
    };
    const window = {
      location: { hostname },
      addEventListener: () => undefined,
      removeEventListener: () => undefined,
      navigator: { credentials: { create: prompt, get: prompt } },
      PublicKeyCredential: {
        parseCreationOptionsFromJSON: (o: unknown) => ({ create: o }),
        parseRequestOptionsFromJSON: (o: unknown) => ({ get: o }),
        isConditionalMediationAvailable: async () => true,
      },
    };
    TestBed.configureTestingModule({
      providers: [{ provide: DOCUMENT, useValue: Object.create(document, { defaultView: { value: window } }) }],
    });
    const auth = TestBed.inject(AuthService);
    auth.postAsSession = async (path, body) => {
      steps.push([path, body]);
      return responses.shift()!;
    };
    auth.session = async () => {
      auth.person.set({ ...person, factors: ['PASSKEY'] });
      return auth.person();
    };
    return { passkeys: TestBed.inject(Passkeys), auth, steps, asked };
  }

  it('is offered only where a browser can make one: not on an IP address', async () => {
    expect(setUp([]).passkeys.supported).toBe(true);
    TestBed.resetTestingModule();
    const test = setUp([], undefined, '127.0.0.1').passkeys;
    expect(test.supported).toBe(false);
    expect(await test.conditional()).toBe(false);
  });

  it('adds one: the device answers the options, the server gets the token, the name and the answer', async () => {
    const { passkeys, auth, steps, asked } = setUp([answer(200, begun), answer(200, { recovery_codes: ['A'] })]);
    auth.person.set({ ...person, state: 'MFA_SETUP_REQUIRED', factors: [] });
    // Nothing comes between the codes and the page: a session that cannot be read now takes none of them away.
    auth.session = () => Promise.reject(new Error('offline'));
    expect(await passkeys.add('iPhone')).toEqual({ ok: true, codes: ['A'] });
    expect(asked).toEqual([{ publicKey: { create: { challenge: 'c' } } }]);
    expect(steps).toEqual([
      ['/auth/passkey/begin', {}],
      ['/auth/passkey/finish', { token: 'T', label: 'iPhone', credential: { id: 'key' } }],
    ]);
    // The step-up prompt knows of it at once, and the set-up is over.
    expect(auth.person()).toMatchObject({ state: 'FULL', factors: ['PASSKEY'] });
  });

  it('names why nothing was stored, and sends a refusal of the device to nobody', async () => {
    const throwing = (name: string) => () => {
      throw new DOMException('no', name);
    };
    for (const [name, problem] of [
      ['NotAllowedError', 'unverified'],
      ['InvalidStateError', 'known'],
    ]) {
      const { passkeys, steps } = setUp([answer(200, begun)], throwing(name!));
      expect(await passkeys.add('iPhone')).toEqual({ ok: false, problem });
      expect(steps).toHaveLength(1);
      TestBed.resetTestingModule();
    }
    for (const [status, error, problem] of [
      [403, 'sign_in_again', 'sign_in_again'],
      [409, 'too_many', 'too_many'],
      [422, 'refused', 'unverified'],
      [422, 'expired', 'expired'],
    ] as const) {
      const { passkeys } = setUp([answer(status, { error })]);
      expect(await passkeys.add('iPhone')).toEqual({ ok: false, problem });
      TestBed.resetTestingModule();
    }
  });

  it('asks for a step-up and reports a server that fails', async () => {
    const stepUp = await setUp([answer(403, { error: 'step_up_required' })])
      .passkeys.add('iPhone')
      .catch((error: unknown) => error);
    expect((stepUp as AuthError).code).toBe('STEP_UP_REQUIRED');
    TestBed.resetTestingModule();
    const failed = await setUp([answer(500, { error: 'internal' })])
      .passkeys.add('iPhone')
      .catch((error: unknown) => error);
    expect((failed as AuthError).code).toBe('UNAVAILABLE');
  });

  it('signs in, waits in the address list when asked to, and tells a refusal from a closed prompt', async () => {
    const first = setUp([answer(200, begun), answer(200, person)]);
    expect(await first.passkeys.signIn(true, new AbortController().signal)).toEqual({ ok: true, person });
    expect(first.auth.person()).toEqual(person);
    expect(first.asked[0]).toMatchObject({ mediation: 'conditional', publicKey: { get: { challenge: 'c' } } });
    TestBed.resetTestingModule();
    const refused = setUp([answer(200, begun), answer(401, { error: 'invalid_credentials' })]);
    expect(await refused.passkeys.signIn()).toEqual({ ok: false, problem: 'refused' });
    expect(refused.auth.person()).toBeNull();
    TestBed.resetTestingModule();
    const late = setUp([answer(200, begun), answer(401, { error: 'expired' })]);
    expect(await late.passkeys.signIn()).toEqual({ ok: false, problem: 'expired' });
    TestBed.resetTestingModule();
    const closed = setUp([answer(200, begun)], () => {
      throw new DOMException('no', 'NotAllowedError');
    });
    expect(await closed.passkeys.verify()).toEqual({ ok: false, problem: 'cancelled' });
    TestBed.resetTestingModule();
    const verified = setUp([answer(200, begun), answer(200, person)]);
    expect(await verified.passkeys.verify()).toEqual({ ok: true, person });
    expect(verified.steps.map(([path]) => path)).toEqual(['/auth/passkey/verify/begin', '/auth/passkey/verify/finish']);
  });
});
