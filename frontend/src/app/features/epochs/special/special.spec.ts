import { GrpcError, GrpcStatus } from 'nggorpc';
import { describe, expect, it, vi } from 'vitest';
import { SpecialDay, SpecialDayTime, SpecialEpoch } from '../../../../gen/schulkern/epochs/v1/special_days';
import { I18n } from '../../../core/i18n/i18n';
import { checkDay, dayDraft, daysOf, errorText, gridTimes, shortDay, spanText, zurichInstant } from './special';

const i18n = { t: (k: string) => k } as unknown as I18n;
const march = (day: number, month = 3) => ({ year: 2027, month, day });
const epochs = [SpecialEpoch.fromPartial({ id: 'e3', number: 3, firstDay: march(1, 2), lastDay: march(9, 4) })];
const time = (weekday: number, startsAt: string, endsAt: string): SpecialDayTime => ({
  weekday,
  startsAt,
  endsAt,
  number: 0,
});

// REQ-CUST-ACAD-110 (UJ-17.S230): what the form of a special day sends, and what it asks for first.
describe('the form of a special day', () => {
  const draft = {
    ...dayDraft(),
    name: ' Projektwoche Wald ',
    first: '08.03.2027',
    last: '12.03.2027',
    classIds: ['c'],
    opens: '08.02.2027',
    closes: '19.02.2027',
  };

  it('names the first field that is missing', () => {
    expect(checkDay({ ...draft, name: ' ' }, epochs).error).toBe('name');
    expect(checkDay({ ...draft, last: '07.03.2027' }, epochs).error).toBe('days');
    expect(checkDay({ ...draft, first: '10.05.2027', last: '11.05.2027' }, epochs).error).toBe('days');
    expect(checkDay({ ...draft, classIds: [] }, epochs).error).toBe('audience');
    expect(checkDay({ ...draft, times: [] }, epochs).error).toBe('times');
    expect(checkDay({ ...draft, times: [time(0, '12:00', '08:00')] }, epochs).error).toBe('times');
    expect(checkDay({ ...draft, opens: '' }, epochs).error).toBe('window');
    expect(checkDay({ ...draft, closes: '08.02.2027', closesAt: '08:00' }, epochs).error).toBe('window');
  });

  it('lies in the epoch of its first day, and opens as it was saved', () => {
    const { fields } = checkDay(draft, epochs);
    expect(fields).toMatchObject({ epochId: 'e3', name: 'Projektwoche Wald', firstDay: march(8), inYearReport: true });
    expect(fields?.windowOpens?.toISOString()).toBe('2027-02-08T07:00:00.000Z');
    const again = dayDraft(SpecialDay.fromPartial({ fields }));
    expect(again).toMatchObject({ first: '08.03.2027', opens: '08.02.2027', opensAt: '08:00', closesAt: '18:00' });
  });

  it('takes a time that every day of a grid has as one of every day', () => {
    const all = [1, 2, 3, 4, 5].map((d) => time(d, '08:00', '09:30'));
    expect(gridTimes([...all, time(3, '10:00', '11:30')])).toEqual([
      time(0, '08:00', '09:30'),
      time(3, '10:00', '11:30'),
    ]);
  });
});

describe('days and moments of a special day', () => {
  it('reads the days, a span and a moment on both sides of the summer time', () => {
    expect(daysOf(march(30), march(2, 4)).map((d) => d.day)).toEqual([30, 31, 1, 2]);
    expect(daysOf(undefined, march(1))).toEqual([]);
    expect(shortDay(march(8), 'de-CH')).toBe('Mo, 08.03.');
    expect(spanText(march(8), march(12))).toBe('08.03.–12.03.2027');
    expect(spanText(march(8), march(8))).toBe('08.03.2027');
    expect(zurichInstant(march(27), '18:00').toISOString()).toBe('2027-03-27T17:00:00.000Z');
    expect(zurichInstant(march(28), '18:00').toISOString()).toBe('2027-03-28T16:00:00.000Z');
  });

  it('says why something was refused, and never the raw reason', () => {
    vi.spyOn(console, 'warn').mockImplementation(() => undefined);
    expect(errorText(i18n, new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'full'))).toBe('special.error.full');
    expect(errorText(i18n, new GrpcError(GrpcStatus.INTERNAL, 'other'))).toBe('special.error.save');
    expect(errorText(i18n, new Error('gone'))).toBe('special.error.save');
  });
});
