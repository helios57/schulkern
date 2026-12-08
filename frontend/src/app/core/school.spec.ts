import { TestBed } from '@angular/core/testing';
import { School } from './school';

// The Vitest server has no /school.json: the page keeps the empty name and, like production, no test build.
describe('School', () => {
  it('keeps an empty name and no test build when the server does not answer', async () => {
    const school = TestBed.inject(School);
    await school.load();
    expect(school.name()).toBe('');
    expect(school.testing()).toBeNull();
  });
});
