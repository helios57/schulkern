import { draftOfLanguages, switchedOff, toggled, withDefault } from './languages';

const ALL = draftOfLanguages({ offered: ['en', 'it-CH', 'de-CH', 'fr-CH'], defaultLanguage: 'de-CH' });

describe('the languages of the school', () => {
  it('opens with the saved choice in the fixed order', () => {
    expect(ALL).toEqual({ offered: ['de-CH', 'fr-CH', 'it-CH', 'en'], def: 'de-CH' });
    expect(draftOfLanguages(undefined).offered).toHaveLength(4);
  });

  it('keeps the default language and says why', () => {
    expect(toggled(ALL, 'de-CH', false)).toBe('default');
    expect(toggled({ offered: ['de-CH'], def: 'de-CH' }, 'de-CH', false)).toBe('last');
    expect(toggled(ALL, 'it-CH', false)).toEqual({ offered: ['de-CH', 'fr-CH', 'en'], def: 'de-CH' });
    expect(toggled({ offered: ['de-CH', 'en'], def: 'de-CH' }, 'fr-CH', true)).toEqual({
      offered: ['de-CH', 'fr-CH', 'en'],
      def: 'de-CH',
    });
  });

  it('offers a language that becomes the default', () => {
    expect(withDefault({ offered: ['de-CH'], def: 'de-CH' }, 'fr-CH')).toEqual({
      offered: ['de-CH', 'fr-CH'],
      def: 'fr-CH',
    });
  });

  it('counts the people of the languages that go, and only of those', () => {
    const reach = {
      google: 0,
      microsoft: 0,
      languages: [
        { language: 'de-CH', people: 90 },
        { language: 'it-CH', people: 3 },
      ],
    };
    const off = { offered: ['de-CH', 'fr-CH'] as const, def: 'de-CH' as const };
    // Nobody uses English: it is not named.
    expect(switchedOff(ALL, off, reach)).toEqual({ languages: ['it-CH'], people: 3 });
    expect(switchedOff(ALL, ALL, reach).people).toBe(0);
    expect(switchedOff(ALL, off, undefined).people).toBe(0);
  });
});
