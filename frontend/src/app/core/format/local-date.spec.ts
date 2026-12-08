import { longDate } from './local-date';

describe('longDate', () => {
  it('names the server day in the page language, whatever the device zone', () => {
    const day = { year: 2027, month: 1, day: 11 };
    expect(longDate(day, 'de-CH')).toBe('Montag, 11. Januar 2027');
    expect(longDate(day, 'fr-CH')).toBe('lundi, 11 janvier 2027');
    expect(longDate(day, 'en')).toBe('Monday, 11 January 2027');
    expect(longDate({ year: 2026, month: 12, day: 31 }, 'it-CH')).toBe('giovedì, 31 dicembre 2026');
  });
});
