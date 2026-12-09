import type { I18n } from '../../../core/i18n/i18n';
import { droppedWeeks, weekDates } from './offering-labels';

const i18n = {
  t: (key: string, params?: Readonly<Record<string, string | number>>) =>
    params ? `${key}${JSON.stringify(params)}` : key,
} as unknown as I18n;

describe('the week programme labels', () => {
  it('writes the dates of a school week, with the month once when it does not change', () => {
    expect(weekDates('2026-10-26', '2026-10-30')).toBe('26.–30.10.');
    expect(weekDates('2026-12-28', '2027-01-01')).toBe('28.12.–01.01.');
  });

  it('names the dropped weeks by position and topic, and says nothing when every week fitted', () => {
    expect(droppedWeeks(i18n, 3, 7, [])).toBe('');
    expect(droppedWeeks(i18n, 3, 7, [{ position: 8, topic: 'Lernkontrolle' }])).toBe(
      'modules.offer.weeksDropped.one{"epoch":3,"n":7,"week":"8 («Lernkontrolle»)"}',
    );
    expect(
      droppedWeeks(i18n, 3, 6, [
        { position: 7, topic: '' },
        { position: 8, topic: 'Test' },
      ]),
    ).toBe('modules.offer.weeksDropped.many{"epoch":3,"n":6,"week":"7, 8 («Test»)"}');
  });
});
