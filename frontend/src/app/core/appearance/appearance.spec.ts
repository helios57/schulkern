import { TestBed } from '@angular/core/testing';
import { Contrast, Scheme } from '../../../gen/schulkern/core/v1/session';
import { I18n, MIRROR_KEY, mirroredLocale } from '../i18n/i18n';
import { Appearance, readMirror } from './appearance';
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

  it('takes the stored choice only when its version is newer than the one held', async () => {
    const appearance = TestBed.inject(Appearance);
    const base = { scheme: 'device', contrast: 'normal', text: '100', locale: 'de-CH' } as const;
    await appearance.adopt({ ...base, scheme: 'dark' }, 3n);
    expect(appearance.prefs().scheme).toBe('dark');
    // An older event (or the same one again) is dropped.
    await appearance.adopt({ ...base, scheme: 'light' }, 2n);
    await appearance.adopt({ ...base, scheme: 'light' }, 3n);
    expect(appearance.prefs().scheme).toBe('dark');
    // The answer to the device's own save: held, not applied again.
    appearance.hold(5n);
    appearance.hold(4n);
    await appearance.adopt({ ...base, text: '125' }, 5n);
    expect(appearance.prefs().text).toBe('100');
    await appearance.adopt({ ...base, text: '125' }, 6n);
    expect(appearance.prefs().text).toBe('125');
    // Signed out: the next person's WhoAmI applies, whatever its version.
    appearance.release();
    await appearance.adopt({ ...base, scheme: 'light' }, 0n);
    expect(appearance.prefs().scheme).toBe('light');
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
