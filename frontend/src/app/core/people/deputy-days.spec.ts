import type { CoachDeputy } from '../../../gen/schulkern/core/v1/people';
import { deputyDays, deputyOn } from './deputy-days';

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

describe('deputyOn', () => {
  const day = (month: number, d: number) => ({ year: 2026, month, day: d });
  const deputy = (id: string, first: [number, number], last: [number, number]): CoachDeputy => ({
    id,
    userId: id,
    name: id,
    firstDay: day(...first),
    lastDay: day(...last),
    studentIds: [],
    toldStudentIds: [],
    tellFamilies: true,
    selected: false,
  });
  const list = [deputy('petra', [11, 2], [11, 13]), deputy('simon', [11, 30], [12, 4])];

  it('finds the deputy from her first to her last day, nobody before, between and after', () => {
    expect(deputyOn(list, day(11, 1))).toBeUndefined();
    expect(deputyOn(list, day(11, 2))?.id).toBe('petra');
    expect(deputyOn(list, day(11, 13))?.id).toBe('petra');
    expect(deputyOn(list, day(11, 14))).toBeUndefined();
    expect(deputyOn(list, day(12, 1))?.id).toBe('simon');
    expect(deputyOn(list, day(12, 5))).toBeUndefined();
    expect(deputyOn(list, undefined)).toBeUndefined();
    expect(deputyOn(undefined, day(11, 2))).toBeUndefined();
  });
});
