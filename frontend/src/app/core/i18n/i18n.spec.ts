import { TestBed } from '@angular/core/testing';
import { Dictionary, I18n, I18nKey, LOCALES, Locale } from './i18n';
import { shellDictionary } from '../shell/shell.i18n';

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

    for (const [locale, plain, signOut] of [
      ['fr-CH', 'Fermer', 'Se déconnecter'],
      ['it-CH', 'Chiudere', 'Esci'],
      ['en', 'Close', 'Sign out'],
      ['de-CH', 'Schliessen', 'Abmelden'],
    ] as const) {
      await i18n.use(locale);
      expect(i18n.locale()).toBe(locale);
      expect(i18n.t(demo('demo.plain'))).toBe(plain);
      expect(i18n.t('shell.account.signout')).toBe(signOut);
      expect(document.documentElement.lang).toBe(locale);
    }
  });

  it("shows the school's own name of a role in every language, and the built-in one when asked for it", async () => {
    const i18n = TestBed.inject(I18n);
    await i18n.use('fr-CH');
    const care = i18n.t('shell.role.CARE_STAFF');
    i18n.setRoleNames([{ role: 'CARE_STAFF', name: 'Hort-Team' }]);
    expect(i18n.t('shell.role.CARE_STAFF')).toBe('Hort-Team');
    expect(i18n.builtin('shell.role.CARE_STAFF')).toBe(care);
    expect(i18n.t('shell.role.TEACHER')).not.toBe('Hort-Team');
    i18n.setRoleNames([]);
    expect(i18n.t('shell.role.CARE_STAFF')).toBe(care);
  });

  it("keeps the school's own name of the Modulform Blockzeit beside the names of the roles, until it is emptied", () => {
    const i18n = TestBed.inject(I18n);
    const builtin = i18n.t('modules.kind.studyTime');
    i18n.setStudyTimeName('Atelierzeit');
    i18n.setRoleNames([{ role: 'CARE_STAFF', name: 'Hort-Team' }]);
    expect(i18n.t('modules.kind.studyTime')).toBe('Atelierzeit');
    i18n.setRoleNames([]);
    expect(i18n.t('modules.kind.studyTime')).toBe('Atelierzeit');
    expect(i18n.t('people.trail.kind.studyTime')).toBe('Atelierzeit');
    i18n.setStudyTimeName('');
    expect(i18n.t('people.trail.kind.studyTime')).toBe('people.trail.kind.studyTime');
    expect(i18n.t('modules.kind.studyTime')).toBe(builtin);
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

  // A loader whose answer for one locale is held back until the test releases it.
  function held(locale: Locale) {
    let release!: () => void;
    const gate = new Promise<void>((resolve) => (release = resolve));
    const heldLoader = async (l: Locale) => {
      if (l === locale) await gate;
      return texts[l];
    };
    return { loader: heldLoader, release };
  }

  it('keeps the texts of a feature that registers while the locale is switching', async () => {
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    const slow = held('en');
    await i18n.register('demo', slow.loader);

    const switching = i18n.use('en');
    // A lazy route arrives in the middle of the switch.
    await i18n.register('late', loader);
    expect(i18n.t(demo('late.plain'))).toBe('Schliessen');
    slow.release();
    await switching;

    expect(i18n.locale()).toBe('en');
    expect(i18n.t(demo('demo.plain'))).toBe('Close');
    expect(i18n.t(demo('late.plain'))).toBe('Close');
  });

  it('loads a feature for the locale that is current when its registration finishes', async () => {
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    const slow = held('de-CH');
    const registering = i18n.register('demo', slow.loader);
    // The locale changes while the feature's de-CH texts are still loading.
    await i18n.use('fr-CH');
    slow.release();
    await registering;

    expect(i18n.locale()).toBe('fr-CH');
    expect(i18n.t(demo('demo.plain'))).toBe('Fermer');
  });

  it('lets the last of two overlapping locale switches win, whichever loads faster', async () => {
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    const slow = held('fr-CH');
    await i18n.register('demo', slow.loader);

    const first = i18n.use('fr-CH');
    const second = i18n.use('en');
    await second;
    expect(i18n.locale()).toBe('en');
    // The earlier switch finishes loading afterwards; its result is stale and dropped.
    slow.release();
    await first;

    expect(i18n.locale()).toBe('en');
    expect(i18n.t(demo('demo.plain'))).toBe('Close');
    expect(document.documentElement.lang).toBe('en');
  });

  it('ships a shell dictionary for every locale', async () => {
    for (const locale of LOCALES) {
      const dictionary = await shellDictionary(locale);
      expect(dictionary['account.label']).toContain('{name}');
      expect(dictionary['account.signout']).toBeTruthy();
    }
  });
});
