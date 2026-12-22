import { TestBed } from '@angular/core/testing';
import { Contrast, Scheme } from '../../../gen/schulkern/core/v1/session';
import { I18n, MIRROR_KEY, mirroredLocale } from '../i18n/i18n';
import { Appearance, Prefs, readMirror } from './appearance';
import { fromWire, toWire } from './wire';

/** A media query of the system that the test can switch, like a person changing her OS setting. */
class SystemQuery {
  matches = false;
  private readonly listeners: ((event: { matches: boolean }) => void)[] = [];
  addEventListener(_: string, listener: (event: { matches: boolean }) => void): void {
    this.listeners.push(listener);
  }
  set(matches: boolean): void {
    this.matches = matches;
    for (const listener of this.listeners) listener({ matches });
  }
}

/** One SetAppearance call as the server receives it; the test decides when it answers. */
interface Call {
  prefs: Prefs;
  answer(version: bigint): void;
}

/** The server side of SetAppearance: calls wait until the test answers them, in order. */
class Server {
  private readonly calls: Call[] = [];
  private readonly waiting: ((call: Call) => void)[] = [];
  readonly send = (prefs: Prefs): Promise<bigint> =>
    new Promise<bigint>((resolve) => {
      const call = { prefs, answer: resolve };
      const waiter = this.waiting.shift();
      if (waiter) waiter(call);
      else this.calls.push(call);
    });
  next(): Promise<Call> {
    const call = this.calls.shift();
    return call ? Promise.resolve(call) : new Promise((resolve) => this.waiting.push(resolve));
  }
  pending(): number {
    return this.calls.length;
  }
}

const root = () => document.documentElement;
const shown = () => ({
  scheme: root().getAttribute('data-scheme'),
  contrast: root().getAttribute('data-contrast'),
  text: root().getAttribute('data-text'),
});

describe('Appearance', () => {
  let dark: SystemQuery;
  let more: SystemQuery;

  beforeEach(() => {
    localStorage.clear();
    dark = new SystemQuery();
    more = new SystemQuery();
    vi.stubGlobal('matchMedia', (query: string) => (query.includes('contrast') ? more : dark));
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    localStorage.clear();
  });

  it('starts from the local mirror and follows the system while the scheme is "device" (UJ-11.E9)', async () => {
    localStorage.setItem(
      MIRROR_KEY,
      JSON.stringify({ scheme: 'device', contrast: 'normal', text: '112', locale: 'it-CH' }),
    );
    const appearance = TestBed.inject(Appearance);
    TestBed.tick();
    expect(TestBed.inject(I18n).locale()).toBe('it-CH');
    expect(appearance.prefs()).toEqual({ scheme: 'device', contrast: 'normal', text: '112', locale: 'it-CH' });
    expect(shown()).toEqual({ scheme: 'light', contrast: 'normal', text: '112' });

    // The system switches to dark, and to more contrast: the page follows without reload.
    dark.set(true);
    TestBed.tick();
    expect(shown().scheme).toBe('dark');
    more.set(true);
    TestBed.tick();
    expect(shown().contrast).toBe('high');

    // With "Hell" chosen it stays light whatever the system does.
    await appearance.choose({ scheme: 'light' });
    TestBed.tick();
    expect(shown()).toEqual({ scheme: 'light', contrast: 'normal', text: '112' });
    dark.set(false);
    dark.set(true);
    TestBed.tick();
    expect(shown().scheme).toBe('light');
  });

  it('applies a choice at once, switches the language and keeps it in the mirror (UJ-11.S8, S13)', async () => {
    const appearance = TestBed.inject(Appearance);
    const i18n = TestBed.inject(I18n);
    await appearance.choose({ scheme: 'dark', contrast: 'high', text: '125', locale: 'fr-CH' });
    TestBed.tick();
    expect(shown()).toEqual({ scheme: 'dark', contrast: 'high', text: '125' });
    expect(i18n.locale()).toBe('fr-CH');
    expect(root().lang).toBe('fr-CH');
    expect(readMirror(localStorage)).toEqual({ scheme: 'dark', contrast: 'high', text: '125', locale: 'fr-CH' });
    expect(mirroredLocale(window)).toBe('fr-CH');
  });

  it('starts in the language of the device while the school offers it, else in the default one (UJ-17.S21)', async () => {
    const appearance = TestBed.inject(Appearance);
    const i18n = TestBed.inject(I18n);
    // A visitor who never chose: the default language, and nothing is remembered of it.
    await appearance.begin(['de-CH', 'fr-CH'], 'fr-CH');
    expect(i18n.locale()).toBe('fr-CH');
    expect(appearance.prefs().locale).toBe('fr-CH');
    expect(readMirror(localStorage)).toEqual({});
    // Her choice counts from then on, and survives another choice.
    await appearance.choose({ locale: 'de-CH' });
    await appearance.begin(['de-CH', 'fr-CH'], 'fr-CH');
    expect(i18n.locale()).toBe('de-CH');
    // Until the school no longer offers it.
    await appearance.begin(['fr-CH', 'en'], 'en');
    expect(i18n.locale()).toBe('en');
    await appearance.choose({ scheme: 'dark' });
    expect(readMirror(localStorage).locale).toBe('en');
  });

  it('takes the stored choice only when its version is newer than the one held', async () => {
    const appearance = TestBed.inject(Appearance);
    const base = { scheme: 'device', contrast: 'normal', text: '100', locale: 'de-CH' } as const;
    await appearance.adopt({ ...base, scheme: 'dark' }, 3n);
    expect(appearance.prefs().scheme).toBe('dark');
    // An older event (or the same one again) is dropped.
    await appearance.adopt({ ...base, scheme: 'light' }, 2n);
    await appearance.adopt({ ...base, scheme: 'light' }, 3n);
    expect(appearance.prefs().scheme).toBe('dark');
    // The answer to the device's own save: held, so its own event is not applied again.
    expect(await appearance.want({ text: '112' }, () => Promise.resolve(5n))).toBe('saved');
    await appearance.adopt({ ...base, scheme: 'dark', text: '125' }, 5n);
    expect(appearance.prefs().text).toBe('112');
    await appearance.adopt({ ...base, text: '125' }, 6n);
    expect(appearance.prefs().text).toBe('125');
    // Signed out: the next person's WhoAmI applies, whatever its version.
    appearance.release();
    await appearance.adopt({ ...base, scheme: 'light' }, 0n);
    expect(appearance.prefs().scheme).toBe('light');
  });

  it('keeps a choice made while a save runs, even when the first save comes back live first (UJ-11.S8)', async () => {
    const appearance = TestBed.inject(Appearance);
    const server = new Server();
    const base = { scheme: 'device', contrast: 'normal', text: '100', locale: 'de-CH' } as const;
    await appearance.adopt(base, 1n);

    // Mirjam clicks "Dunkel": save 1 is sent.
    const first = appearance.want({ scheme: 'dark' }, server.send);
    const save1 = await server.next();
    expect(save1.prefs).toEqual({ ...base, scheme: 'dark' });

    // Before save 1 answers she clicks "Sehr gross": it applies at once and waits for save 1.
    expect(await appearance.want({ text: '125' }, server.send)).toBe('queued');
    expect(appearance.prefs()).toEqual({ ...base, scheme: 'dark', text: '125' });

    // Save 1's own live event, then a WhoAmI after a reconnect, arrive before its answer.
    await appearance.adopt({ ...base, scheme: 'dark' }, 2n);
    expect(appearance.prefs()).toEqual({ ...base, scheme: 'dark', text: '125' });
    await appearance.adopt({ ...base, scheme: 'dark' }, 2n);
    TestBed.tick();
    expect(shown()).toEqual({ scheme: 'dark', contrast: 'normal', text: '125' });

    // Save 1 answers; save 2 sends both choices, and only then is the page "Gespeichert".
    save1.answer(2n);
    const save2 = await server.next();
    expect(save2.prefs).toEqual({ ...base, scheme: 'dark', text: '125' });
    save2.answer(3n);
    expect(await first).toBe('saved');
    expect(server.pending()).toBe(0);
    expect(appearance.prefs()).toEqual({ ...base, scheme: 'dark', text: '125' });

    // Saved: a newer choice from another device applies again.
    await appearance.adopt({ ...base, text: '112' }, 4n);
    expect(appearance.prefs()).toEqual({ ...base, text: '112' });
  });

  it('never saves a language that did not load (offline, or chunks replaced by a roll-out)', async () => {
    const appearance = TestBed.inject(Appearance);
    const i18n = TestBed.inject(I18n);
    const base = { scheme: 'device', contrast: 'normal', text: '100', locale: 'de-CH' } as const;
    await appearance.adopt(base, 1n);
    await i18n.register('offline', (locale) =>
      locale === 'it-CH' ? Promise.reject(new Error('chunk failed')) : Promise.resolve({}),
    );
    const server = new Server();
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => undefined);
    expect(await appearance.want({ locale: 'it-CH' }, server.send)).toBe('failed');
    warn.mockRestore();
    expect(i18n.locale()).toBe('de-CH');
    expect(appearance.prefs().locale).toBe('de-CH');
    expect(server.pending()).toBe(0);

    // The next choice saves German, as the device shows it.
    const saved = appearance.want({ scheme: 'dark' }, server.send);
    const save = await server.next();
    expect(save.prefs).toEqual({ ...base, scheme: 'dark' });
    save.answer(2n);
    expect(await saved).toBe('saved');
  });

  it("shows what its save stored, also when another device's change came in before the answer", async () => {
    const appearance = TestBed.inject(Appearance);
    const server = new Server();
    const base = { scheme: 'device', contrast: 'normal', text: '100', locale: 'de-CH' } as const;
    await appearance.adopt(base, 1n);

    // This device saves Dunkel; before the answer, her other device's Hoher Kontrast arrives (v2).
    const saved = appearance.want({ scheme: 'dark' }, server.send);
    const save = await server.next();
    await appearance.adopt({ ...base, contrast: 'high' }, 2n);
    expect(appearance.prefs()).toEqual({ ...base, scheme: 'dark', contrast: 'high' });

    // The server stores the save as v3 (normal contrast), and every device shows that.
    save.answer(3n);
    expect(await saved).toBe('saved');
    expect(appearance.prefs()).toEqual({ ...base, scheme: 'dark', contrast: 'normal' });
  });

  it('shows the newer change of another device when its own answer comes back late', async () => {
    const appearance = TestBed.inject(Appearance);
    const server = new Server();
    const base = { scheme: 'dark', contrast: 'normal', text: '100', locale: 'de-CH' } as const;
    await appearance.adopt(base, 3n);

    // The phone saves Sehr gross (stored as v4); then the desktop saves Hell with Normal text (v5).
    const saved = appearance.want({ text: '125' }, server.send);
    const save = await server.next();
    expect(save.prefs).toEqual({ ...base, text: '125' });
    // Both events reach the phone before its answer.
    await appearance.adopt({ ...base, text: '125' }, 4n);
    await appearance.adopt({ ...base, scheme: 'light', text: '100' }, 5n);
    save.answer(4n);
    expect(await saved).toBe('saved');
    // The server holds v5: Hell, Normal text; so does the phone.
    expect(appearance.prefs()).toEqual({ ...base, scheme: 'light', text: '100' });
    TestBed.tick();
    expect(shown()).toEqual({ scheme: 'light', contrast: 'normal', text: '100' });
    expect(server.pending()).toBe(0);
  });

  it('takes a stored language that failed to load again later, and never rejects (WhoAmI, events)', async () => {
    const appearance = TestBed.inject(Appearance);
    const i18n = TestBed.inject(I18n);
    const base = { scheme: 'device', contrast: 'normal', text: '100', locale: 'de-CH' } as const;
    await appearance.adopt(base, 1n);
    let online = false;
    await i18n.register('offline', (locale) =>
      locale === 'it-CH' && !online ? Promise.reject(new Error('chunk failed')) : Promise.resolve({}),
    );
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => undefined);

    // Her Italian (v2) arrives while the chunk cannot load: nothing changes, nothing rejects.
    await expect(appearance.adopt({ ...base, locale: 'it-CH', scheme: 'dark' }, 2n)).resolves.toBeUndefined();
    expect(warn).toHaveBeenCalled();
    warn.mockRestore();
    expect(i18n.locale()).toBe('de-CH');
    expect(appearance.prefs()).toEqual(base);

    // The WhoAmI after the reconnect reports the same version: now it applies.
    online = true;
    await appearance.adopt({ ...base, locale: 'it-CH', scheme: 'dark' }, 2n);
    expect(i18n.locale()).toBe('it-CH');
    expect(appearance.prefs()).toEqual({ ...base, locale: 'it-CH', scheme: 'dark' });
  });

  it('reports a failed save and shows the stored choice again', async () => {
    const appearance = TestBed.inject(Appearance);
    const base = { scheme: 'device', contrast: 'normal', text: '100', locale: 'de-CH' } as const;
    await appearance.adopt(base, 1n);
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => undefined);
    expect(await appearance.want({ scheme: 'light' }, () => Promise.reject(new Error('offline')))).toBe('failed');
    expect(warn).toHaveBeenCalled();
    warn.mockRestore();
    expect(appearance.prefs().scheme).toBe('device');
    await appearance.adopt({ ...base, scheme: 'dark' }, 2n);
    expect(appearance.prefs().scheme).toBe('dark');
  });

  it('reads only known values from the mirror, and nothing from blocked storage', () => {
    localStorage.setItem(MIRROR_KEY, JSON.stringify({ scheme: 'sepia', contrast: 'high', text: 150, locale: 'rm' }));
    expect(readMirror(localStorage)).toEqual({ contrast: 'high' });
    localStorage.setItem(MIRROR_KEY, 'not json');
    expect(readMirror(localStorage)).toEqual({});
    expect(mirroredLocale(window)).toBeUndefined();
    localStorage.setItem(MIRROR_KEY, 'null');
    expect(readMirror(localStorage)).toEqual({});
    const blocked = {
      getItem: () => {
        throw new Error('blocked');
      },
    } as unknown as Storage;
    expect(readMirror(blocked)).toEqual({});
    expect(readMirror(undefined)).toEqual({});
  });

  it('maps the wire both ways', () => {
    const prefs = fromWire({ scheme: Scheme.SCHEME_DARK, contrast: Contrast.CONTRAST_HIGH, textSize: 125 }, 'it-CH');
    expect(prefs).toEqual({ scheme: 'dark', contrast: 'high', text: '125', locale: 'it-CH' });
    expect(toWire(prefs)).toEqual({
      appearance: { scheme: Scheme.SCHEME_DARK, contrast: Contrast.CONTRAST_HIGH, textSize: 125 },
      locale: 'it-CH',
    });
    expect(fromWire(undefined, 'xx')).toEqual({ scheme: 'device', contrast: 'normal', text: '100', locale: 'de-CH' });
    expect(fromWire({ scheme: Scheme.SCHEME_LIGHT, contrast: Contrast.CONTRAST_NORMAL, textSize: 112 }, 'en')).toEqual({
      scheme: 'light',
      contrast: 'normal',
      text: '112',
      locale: 'en',
    });
    expect(toWire({ scheme: 'device', contrast: 'normal', text: '100', locale: 'en' }).appearance.scheme).toBe(
      Scheme.SCHEME_DEVICE,
    );
  });
});
