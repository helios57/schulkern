import { TestBed } from '@angular/core/testing';
import { Dictionary, I18n, I18nKey, LOCALES, Locale, pickLocale } from './i18n';
import { shellDictionary } from '../shell/shell.i18n';

describe('pickLocale', () => {
  it('prefers an exact match, then the language, then de-CH', () => {
    expect(pickLocale(['fr-CH', 'de-CH'])).toBe('fr-CH');
    expect(pickLocale(['it'])).toBe('it-CH');
    expect(pickLocale(['de-DE', 'en'])).toBe('de-CH');
    expect(pickLocale(['en-GB'])).toBe('en');
    expect(pickLocale(['pt-BR', 'FR-fr'])).toBe('fr-CH');
    expect(pickLocale(['pt-BR'])).toBe('de-CH');
    expect(pickLocale([])).toBe('de-CH');
  });
});

describe('I18n', () => {
  const texts: Record<Locale, Dictionary> = {
    'de-CH': { hello: 'Grüezi {name}', plain: 'Schliessen' },
    'fr-CH': { hello: 'Bonjour {name}', plain: 'Fermer' },
    'it-CH': { hello: 'Buongiorno {name}', plain: 'Chiudere' },
    en: { hello: 'Hello {name}', plain: 'Close' },
  };
  const loader = (locale: Locale) => Promise.resolve(texts[locale]);
  // The "demo" feature exists only in this spec, so its keys are not in the typed union.
  const demo = (key: string) => key as I18nKey;

  it('returns the text of the current locale and fills placeholders', async () => {
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('demo', loader);

    expect(i18n.t(demo('demo.plain'))).toBe('Schliessen');
    expect(i18n.t(demo('demo.hello'), { name: 'Nora' })).toBe('Grüezi Nora');
    expect(i18n.t(demo('demo.hello'), {})).toBe('Grüezi {name}');
  });

  it('shows the key when a text or a feature is missing', async () => {
    const i18n = TestBed.inject(I18n);
    await i18n.register('demo', loader);
    expect(i18n.t(demo('demo.missing'))).toBe('demo.missing');
    expect(i18n.t(demo('other.plain'))).toBe('other.plain');
    expect(i18n.t(demo('nodot'))).toBe('nodot');
  });

  it('switches every registered feature at runtime and sets the document language', async () => {
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('demo', loader);
    await i18n.register('shell', shellDictionary);

    for (const [locale, plain, ready] of [
      ['fr-CH', 'Fermer', 'Prêt'],
      ['it-CH', 'Chiudere', 'Pronto'],
      ['en', 'Close', 'Ready'],
      ['de-CH', 'Schliessen', 'Bereit'],
    ] as const) {
      await i18n.use(locale);
      expect(i18n.locale()).toBe(locale);
      expect(i18n.t(demo('demo.plain'))).toBe(plain);
      expect(i18n.t('shell.start.status.ready')).toBe(ready);
      expect(document.documentElement.lang).toBe(locale);
    }
  });

  it('keeps the old texts until the new locale is loaded', async () => {
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    let release!: (d: Dictionary) => void;
    await i18n.register('demo', (locale) =>
      locale === 'en' ? new Promise<Dictionary>((resolve) => (release = resolve)) : loader(locale),
    );

    const switching = i18n.use('en');
    expect(i18n.locale()).toBe('de-CH');
    expect(i18n.t(demo('demo.plain'))).toBe('Schliessen');
    release(texts.en);
    await switching;
    expect(i18n.t(demo('demo.plain'))).toBe('Close');
  });

  it('ships a shell dictionary for every locale', async () => {
    for (const locale of LOCALES) {
      const dictionary = await shellDictionary(locale);
      expect(dictionary['start.title']).toBe('Schulkern');
    }
  });
});
