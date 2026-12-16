import { deputyDays } from './deputy-days';

describe('deputyDays', () => {
  it('names the year once within a year, twice across two', () => {
    expect(deputyDays({ year: 2026, month: 11, day: 2 }, { year: 2026, month: 11, day: 13 })).toEqual({
      from: '02.11.',
      to: '13.11.2026',
    });
    expect(deputyDays({ year: 2026, month: 12, day: 28 }, { year: 2027, month: 1, day: 8 })).toEqual({
      from: '28.12.2026',
      to: '08.01.2027',
    });
    expect(deputyDays(undefined, undefined)).toEqual({ from: '', to: '' });
  });
});
