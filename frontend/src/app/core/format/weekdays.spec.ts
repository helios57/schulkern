import { parseTime, weekdayList, weekdayName } from './weekdays';

describe('weekdays and times of day', () => {
  it('names a weekday in the language of the page', () => {
    expect([weekdayName(1, 'de-CH'), weekdayName(5, 'fr-CH'), weekdayName(3, 'it-CH'), weekdayName(2, 'en')]).toEqual([
      'Montag',
      'vendredi',
      'mercoledì',
      'Tuesday',
    ]);
    expect([weekdayList([1, 2, 4], 'de-CH'), weekdayList([1, 5], 'fr-CH')]).toEqual(['Mo, Di, Do', 'lun, ven']);
  });

  it('reads a time as people type it', () => {
    expect(['7:30', '0730', '07.30', ' 15:05 ', '24:00', '12:60', '', 'x'].map(parseTime)).toEqual([
      '07:30',
      '07:30',
      '07:30',
      '15:05',
      undefined,
      undefined,
      undefined,
      undefined,
    ]);
  });
});
