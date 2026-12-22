import { TestBed } from '@angular/core/testing';
import { School } from './school';

// The Vitest server has no /school.json: the page keeps the empty name and, like production, no test build.
describe('School', () => {
  it('keeps an empty name and no test build when the server does not answer', async () => {
    const school = TestBed.inject(School);
    await school.load();
    expect(school.name()).toBe('');
    expect(school.testing()).toBeNull();
    expect(school.privacyUrl()).toBe('');
    expect(school.providers()).toEqual([]);
  });

  it('applies a live change of the names and links only an https privacy notice', () => {
    const school = TestBed.inject(School);
    school.apply({
      name: 'Freie Spiel-Schule',
      shortName: 'Spielschule',
      privacyUrl: 'https://www.example.ch/datenschutz',
    });
    expect(school.name()).toBe('Freie Spiel-Schule');
    expect(school.shortName()).toBe('Spielschule');
    expect(school.privacyUrl()).toBe('https://www.example.ch/datenschutz');
    school.apply({ name: 'A', shortName: 'B', privacyUrl: 'javascript:alert(1)' });
    expect(school.privacyUrl()).toBe('');
  });

  it('loads the stylesheet again for a newer theme only, and keeps one link', () => {
    const head = document.head;
    head.insertAdjacentHTML('beforeend', '<link rel="stylesheet" href="theme.css" />');
    const links = () => [...head.querySelectorAll('link[href^="theme.css"]')];
    try {
      const school = TestBed.inject(School);
      // The start: the page has just loaded this version.
      school.applyTheme(3, false);
      expect(links()).toHaveLength(1);
      expect(school.logo()).toBe('');
      // A live change: the new link waits behind the old one until it has loaded.
      school.applyTheme(4, true);
      expect(school.logo()).toBe('/logo.png?v=4');
      expect(links().map((l) => l.getAttribute('href'))).toEqual(['theme.css', 'theme.css?v=4']);
      const first = links()[1]!;
      // Another change arrives before the first has loaded.
      school.applyTheme(5, true);
      first.dispatchEvent(new Event('load'));
      expect(links().map((l) => l.getAttribute('href'))).toEqual(['theme.css?v=4', 'theme.css?v=5']);
      links()[1]!.dispatchEvent(new Event('load'));
      expect(links().map((l) => l.getAttribute('href'))).toEqual(['theme.css?v=5']);
      // An older event changes nothing.
      school.applyTheme(4, false);
      expect(school.logo()).toBe('/logo.png?v=5');
      expect(links()).toHaveLength(1);
      // A stylesheet that does not arrive leaves the page as it is.
      school.applyTheme(6, true);
      links()[1]!.dispatchEvent(new Event('error'));
      expect(links().map((l) => l.getAttribute('href'))).toEqual(['theme.css?v=5']);
    } finally {
      for (const link of links()) link.remove();
    }
  });

  it('takes the offered languages in the fixed order and ignores an answer without them', () => {
    const school = TestBed.inject(School);
    expect(school.locales()).toHaveLength(4);
    school.applyLanguages(['en', 'fr-CH', 'rm'], 'fr-CH');
    expect(school.locales()).toEqual(['fr-CH', 'en']);
    expect(school.defaultLocale()).toBe('fr-CH');
    school.applyLanguages(undefined, undefined);
    expect(school.locales()).toEqual(['fr-CH', 'en']);
    school.applyLanguages(['en'], 'de-CH');
    expect(school.defaultLocale()).toBe('en');
  });
});
