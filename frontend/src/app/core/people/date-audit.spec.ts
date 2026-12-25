import { expect, it } from 'vitest';
import { dateChange } from './date-audit';

const i18n = {
  t: (key: string, params?: object) => key.replace('people.trail.change.', '') + JSON.stringify(params ?? ''),
};

it.each([
  ['date', '', 'x', 'dateAdded'],
  ['date', 'x', 'y', 'dateChanged'],
  ['date', 'x', '', 'dateRemoved'],
  ['kind', '', 'x', 'dateKindAdded'],
  ['kind', 'x', 'y', 'dateKindChanged'],
  ['kind', 'x', '', 'dateKindRemoved'],
  ['copy', '2026/27', '2027/28 · 3', 'datesCopied'],
  ['release', '', '2027/28 · 3', 'datesReleased'],
  ['import', '', '2027/28 · 3', 'datesImported'],
  ['letter', '', '2027/28', 'dateLetter'],
])('says in the trail what happened to the dates: %s %s %s', (field, before, after, text) => {
  expect(dateChange(i18n as never, { action: 'SCHOOL_DATE_CHANGED', field, before, after })).toMatch(
    new RegExp(`^${text}{`),
  );
});

it('says where somebody works, and knows nothing of other entries', () => {
  const change = { action: 'STAFF_PLACES_CHANGED', field: 'places', before: '', after: 'Lernwil' };
  expect(dateChange(i18n as never, change)).toBe('staffPlaces{"before":"staffPlaces.all\\"\\"","after":"Lernwil"}');
  expect(dateChange(i18n as never, { ...change, action: 'SETTINGS_CHANGED' })).toBeUndefined();
});
