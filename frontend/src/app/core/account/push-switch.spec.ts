import { ComponentFixture, TestBed } from '@angular/core/testing';
import { GrpcError, GrpcStatus, NG_GO_RPC_CLIENT } from 'nggorpc';
import { Observable, of, throwError } from 'rxjs';
import { I18n } from '../i18n/i18n';
import { accountDictionary } from './account.i18n';
import { PageOwner } from '../page-owner';
import { PushBrowser, PushDevice, PushHurdle } from './push-device';
import { knownPush, rememberPush } from './push-known';
import { PushSwitch } from './push-switch';

// The switch *Push auf diesem Gerät* (slice 8A.5) where a browser of a test cannot be brought: a phone without the home screen, a person who says
// no, an answer that never comes.

describe('the pushes to this device', () => {
  let f: ComponentFixture<PushSwitch>;
  let on: boolean;
  let publicKey: Uint8Array;
  let sent: unknown[];
  let fails: boolean;
  let refused: boolean;
  const held = (endpoint: string) => ({
    endpoint,
    getKey: (name: string) => new Uint8Array(name === 'auth' ? 16 : 65).buffer,
  });
  const wire = (endpoint: string) => ({ endpoint, p256dh: new Uint8Array(65), auth: new Uint8Array(16) });
  const browser = {
    hurdle: vi.fn<() => PushHurdle | undefined>(),
    allowed: vi.fn(() => true),
    subscribe: vi.fn(),
    again: vi.fn(),
    current: vi.fn(),
    unsubscribe: vi.fn(() => Promise.resolve()),
  };
  const box = () => (f.nativeElement as HTMLElement).querySelector<HTMLInputElement>('[data-e2e="account.push"]')!;
  const words = (e2e: string) =>
    (f.nativeElement as HTMLElement).querySelector(`[data-e2e="${e2e}"]`)?.textContent?.trim() ?? '';
  const settle = async () => {
    for (let round = 0; round < 4; round++) {
      f.detectChanges();
      await f.whenStable();
      for (let tick = 0; tick < 10; tick++) await Promise.resolve();
    }
  };

  beforeEach(async () => {
    [on, refused, fails, sent, publicKey] = [false, false, false, [], new Uint8Array(65)];
    rememberPush('', '');
    for (const f of [browser.hurdle, browser.subscribe, browser.again, browser.current]) f.mockReset();
    browser.unsubscribe.mockClear();
    const transport = {
      request: (_: unknown, m: { name: string }, request: { subscription?: unknown }): Observable<unknown> => {
        if (m.name === 'GetPush') return of({ publicKey, on, refused });
        if (fails) return throwError(() => new GrpcError(GrpcStatus.UNAVAILABLE, 'gone'));
        sent.push(request);
        on = !!request.subscription && (m.name === 'SetPush' || on);
        if (m.name === 'SetPush') refused = false;
        return of({ push: { publicKey, on, refused } });
      },
    };
    TestBed.configureTestingModule({
      providers: [
        PushDevice,
        { provide: PushBrowser, useValue: browser },
        { provide: PageOwner, useValue: { account: 'mirjam' } },
        { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => transport } },
      ],
    });
    await TestBed.inject(I18n).register('account', accountDictionary);
    f = TestBed.createComponent(PushSwitch);
  });

  const load = async (hurdle?: PushHurdle) => {
    browser.hurdle.mockReturnValue(hurdle);
    await TestBed.inject(PushDevice).load();
    await settle();
  };
  const click = async () => {
    box().click();
    await settle();
  };

  it('switches on with what the browser hands out, and off', async () => {
    await load();
    browser.subscribe.mockResolvedValue(held('https://fcm.googleapis.com/x'));
    await click();
    expect(browser.subscribe).toHaveBeenCalledWith(publicKey);
    expect(sent).toEqual([{ subscription: wire('https://fcm.googleapis.com/x'), endpoint: '' }]);
    expect(knownPush()).toEqual({ endpoint: 'https://fcm.googleapis.com/x', account: 'mirjam' });
    expect(box().checked).toBe(true);
    expect(words('account.push.status')).toContain('Push auf diesem Gerät ein.');
    await click();
    expect(sent.at(-1)).toEqual({ subscription: undefined, endpoint: 'https://fcm.googleapis.com/x' });
    expect(knownPush().endpoint).toBe('');
    expect(browser.unsubscribe).toHaveBeenCalled();
    expect(words('account.push.status')).toBe('Gespeichert: Push auf diesem Gerät aus.');
  });

  it('stays off when she says no to the browser, or the server does not answer', async () => {
    await load();
    browser.subscribe.mockResolvedValue(undefined);
    browser.hurdle.mockReturnValue('denied');
    await click();
    expect(sent).toEqual([]);
    expect(box().checked).toBe(false);
    expect(words('account.push.hurdle')).toContain('blockiert Mitteilungen');
    expect(box().disabled).toBe(true);

    await load();
    browser.hurdle.mockReturnValue(undefined);
    browser.subscribe.mockResolvedValue({ endpoint: 'x', getKey: () => new ArrayBuffer(1) });
    fails = true;
    await click();
    expect(box().checked).toBe(false);
    expect(words('account.push.failed')).toContain('nicht umgestellt');
  });

  it('says what stands in the way, and lets her switch off all the same', async () => {
    await load('homeScreen');
    expect(box().disabled).toBe(true);
    expect(words('account.push.apple')).toContain('Home-Bildschirm');
    expect(words('account.push.hurdle')).toBe('');
    await load('none');
    expect(words('account.push.hurdle')).toBe('Dieser Browser kann kein Push.');
    on = true;
    await load('denied');
    expect(box().disabled).toBe(false);
    await click();
    expect(on).toBe(false);
  });

  it('says that the browser’s question was closed, and that the push service took nothing more', async () => {
    refused = true;
    await load();
    expect(words('account.push.refused')).toContain('nichts mehr angenommen');
    browser.subscribe.mockResolvedValue(undefined);
    await click();
    expect(box().checked).toBe(false);
    expect(words('account.push.status')).toContain('wähle in der Frage des Browsers «Zulassen»');
    browser.subscribe.mockResolvedValue(held('b'));
    await click();
    expect(box().checked).toBe(true);
    expect(words('account.push.refused')).toBe('');
  });

  // At every start of the app: what the browser holds, what it remembers, what the server says, and what follows.
  it.each<[string, { now?: string; known?: string; on?: boolean; refused?: boolean; allowed?: boolean }, object]>([
    ['nothing is asked without pushes', {}, { asked: undefined, known: '', gone: false }],
    ['the same goes on', { now: 'a', known: 'a', on: true }, { asked: ['a', 'a'], known: 'a', gone: false }],
    ['a new address', { now: 'b', known: 'a', on: true }, { asked: ['a', 'b'], known: 'b', gone: false }],
    ['the store was cleared', { now: 'a', on: true }, { asked: ['a', 'a'], known: 'a', gone: false }],
    ['the browser lost it', { known: 'a', on: true }, { asked: ['a', 'again'], known: 'again', gone: false }],
    ['she took the yes back', { known: 'a', on: true, allowed: false }, { asked: ['a', ''], known: '', gone: true }],
    ['ended on the server', { now: 'a', known: 'a' }, { asked: ['a', 'a'], known: '', gone: true }],
    ['refused', { now: 'a', known: 'a', refused: true }, { asked: ['a', 'a'], known: 'a', gone: true }],
  ])('at the start of the app: %s', async (_, before, after) => {
    rememberPush(before.known ?? '', 'mirjam');
    [on, refused] = [before.on ?? false, before.refused ?? false];
    browser.allowed.mockReturnValue(before.allowed ?? true);
    browser.current.mockResolvedValue(before.now ? held(before.now) : undefined);
    browser.again.mockResolvedValue(held('again'));
    await TestBed.inject(PushDevice).renew();
    const [asked] = sent as { endpoint: string; subscription?: { endpoint: string } }[];
    expect({
      asked: asked && [asked.endpoint, asked.subscription?.endpoint ?? ''],
      known: knownPush().endpoint,
      gone: browser.unsubscribe.mock.calls.length > 0,
    }).toEqual(after);
  });
});
