import { plusDays, plusMonths, readField, weekday, weeksOf, writeField } from './days';

const day = (year: number, month: number, d: number) => ({ year, month, day: d });

// Issue 521, UJ-17.S181: the days of the calendar, without a clock and without a time zone.
describe('the days of the calendar', () => {
  it('goes over the ends of months and years', () => {
    expect(plusDays(day(2026, 12, 31), 1)).toEqual(day(2027, 1, 1));
    expect(plusDays(day(2027, 3, 28), 1)).toEqual(day(2027, 3, 29)); // the summer time begins
    expect(plusMonths(day(2027, 1, 31), 1)).toEqual(day(2027, 2, 28));
    expect(plusMonths(day(2028, 3, 31), -1)).toEqual(day(2028, 2, 29));
    expect(plusMonths(day(2027, 1, 15), -1)).toEqual(day(2026, 12, 15));
  });

  it('shows whole weeks from Monday to Sunday', () => {
    expect(weekday(day(2027, 1, 11))).toBe(0);
    const weeks = weeksOf(day(2027, 1, 11));
    expect([weeks.length, weeks[0]![0], weeks.at(-1)![6]]).toEqual([5, day(2026, 12, 28), day(2027, 1, 31)]);
    expect(weeksOf(day(2027, 2, 1))).toHaveLength(4); // 1 February 2027 is a Monday
    expect(weeksOf(day(2027, 5, 9))).toHaveLength(6);
  });

  it('reads and writes both kinds of fields, and no day that does not exist', () => {
    expect(readField('2026-11-02')).toEqual(day(2026, 11, 2));
    expect(readField(' 2.1.2027 ')).toEqual(day(2027, 1, 2));
    for (const text of ['', '31.02.2027', '2027-13-01', '11.01.27', 'heute']) expect(readField(text)).toBeUndefined();
    expect([writeField(day(2027, 1, 2), false), writeField(day(2027, 1, 2), true)]).toEqual([
      '02.01.2027',
      '2027-01-02',
    ]);
  });
});
