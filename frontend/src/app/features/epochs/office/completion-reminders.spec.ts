import { describe, expect, it } from 'vitest';
import { daysOf, parseDays, remindersOf } from './completion-reminders';

describe('the reminders of open completions', () => {
  it('reads a whole number of days from 1 to 99 only', () => {
    expect(parseDays(' 7 ')).toBe(7);
    expect(parseDays('99')).toBe(99);
    for (const bad of ['', '0', '100', '-1', '1.5', 'x']) expect(parseDays(bad)).toBeUndefined();
  });

  it('checks the days of the counted reminders and leaves the others to the server', () => {
    expect(remindersOf(2, ['5', '10', ''])).toEqual({ count: 2, firstDays: 5, secondDays: 10, thirdDays: 0 });
    expect(remindersOf(3, ['5', '10', ''])).toBeUndefined();
    expect(remindersOf(0, ['', '', ''])).toEqual({ count: 0, firstDays: 0, secondDays: 0, thirdDays: 0 });
    expect(daysOf({ count: 1, firstDays: 7, secondDays: 14, thirdDays: 7 })).toEqual([7, 14, 7]);
  });
});
