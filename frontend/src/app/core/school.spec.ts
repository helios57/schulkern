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
});
