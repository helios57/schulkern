import { signal } from '@angular/core';
import { Factor } from './auth.service';
import { FactorWay } from './factor-way';

describe('FactorWay', () => {
  const by = (factors: Factor[], supported = true) => new FactorWay(signal(factors), supported);

  it('starts with the app, else with the passkey, else with a recovery code', () => {
    expect(by(['TOTP']).way()).toBe('code');
    expect(by(['TOTP', 'PASSKEY']).way()).toBe('code');
    expect(by(['PASSKEY']).way()).toBe('passkey');
    // A browser that cannot use passkeys: her recovery codes are what is left.
    expect(by(['PASSKEY'], false).way()).toBe('recovery');
    // A page that does not know the factors yet asks for the code.
    expect(by([]).way()).toBe('code');
  });

  it('offers only what the account has and the browser can', () => {
    expect([by(['TOTP']).hasApp(), by(['TOTP']).hasPasskey()]).toEqual([true, false]);
    expect([by(['PASSKEY']).hasApp(), by(['PASSKEY']).hasPasskey()]).toEqual([false, true]);
    expect(by(['TOTP', 'PASSKEY'], false).hasPasskey()).toBe(false);
  });

  it('keeps the way she picked', () => {
    const ways = by(['TOTP', 'PASSKEY']);
    ways.pick('passkey');
    expect(ways.way()).toBe('passkey');
    ways.pick('recovery');
    expect(ways.way()).toBe('recovery');
  });
});
