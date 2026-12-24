import { Absence, AbsenceHalf, AbsenceState } from '../../../gen/schulkern/absences/v1/absences';
import {
  categoryText,
  dayOfIso,
  daysText,
  nextSchoolday,
  plusDays,
  shortDay,
  spanText,
  stateLook,
} from './absence-text';
import { ChangeDraft, backDay, canShorten, changeDraft, reportDays, reportDraft, severalDays } from './report-form';

const day = (year: number, month: number, date: number) => ({ year, month, day: date });

const absence = (patch: Partial<Absence> = {}): Absence => ({
  id: 'a',
  requestId: '',
  studentId: 's',
  studentName: 'Leo Keller',
  className: '',
  firstDay: day(2026, 11, 16),
  lastDay: day(2026, 11, 20),
  half: AbsenceHalf.ABSENCE_HALF_DAY,
  category: { id: 'ill', builtin: 'ILLNESS', label: '' },
  note: '',
  reportedBy: 'Mirjam Keller',
  reportedAt: undefined,
  state: AbsenceState.ABSENCE_STATE_ACTIVE,
  decidedBy: '',
  decisionReason: '',
  version: 1n,
  changeable: true,
  ...patch,
});

const i18n = {
  t: (key: string, params?: Record<string, unknown>) => (params ? `${key} ${JSON.stringify(params)}` : key),
  locale: () => 'de-CH',
} as never;

describe('the days of a report', () => {
  const draft = reportDraft('leo', 'ill', day(2026, 11, 17));

  it('opens on today, the whole day', () => {
    expect(reportDays(draft)).toEqual({
      days: { firstDay: day(2026, 11, 17), lastDay: day(2026, 11, 17), half: AbsenceHalf.ABSENCE_HALF_DAY },
      errors: {},
    });
  });

  it('takes a half of one day, whatever stood in the last day', () => {
    const { days } = reportDays({ ...draft, span: 'pm', last: 'x' });
    expect(days?.half).toBe(AbsenceHalf.ABSENCE_HALF_AFTERNOON);
    expect(days?.lastDay).toEqual(day(2026, 11, 17));
  });

  it('says which day is wrong', () => {
    expect(reportDays({ ...draft, first: '31.2.2026' }).errors).toEqual({ first: 'absences.error.day' });
    expect(reportDays({ ...draft, span: 'range', last: '16.11.2026' }).errors).toEqual({
      last: 'absences.error.order',
    });
    expect(reportDays({ ...draft, span: 'range', last: '' }).errors).toEqual({ last: 'absences.error.day' });
    expect(reportDays({ ...draft, span: 'range', last: '17.11.2028' }).errors).toEqual({ last: 'absences.error.long' });
  });
});

describe('a change of an absence', () => {
  const error = (d: Partial<ChangeDraft>) => backDay(absence(), { ...changeDraft(absence()), ...d }).error;

  it('opens with nothing chosen and takes one of the days of the absence', () => {
    const d = changeDraft(absence());
    expect([d.kind, d.day, d.afternoon]).toEqual(['', '', false]);
    expect(error({})).toBe('absences.error.day');
    expect(error({ day: '23.11.2026' })).toBe('absences.error.outside');
    expect(error({ day: '16.11.2026' })).toBe('absences.error.all');
    expect(backDay(absence(), { ...d, day: '18.11.2026' })).toEqual({ day: day(2026, 11, 18), afternoon: false });
    expect(backDay(absence(), { ...d, day: '16.11.2026', afternoon: true }).day).toEqual(day(2026, 11, 16));
  });

  it('cuts the only day to its morning', () => {
    const one = absence({ lastDay: day(2026, 11, 16) });
    expect(backDay(one, changeDraft(one))).toEqual({ day: day(2026, 11, 16), afternoon: true });
  });

  it('can only withdraw a half-day', () => {
    const half = absence({ lastDay: day(2026, 11, 16), half: AbsenceHalf.ABSENCE_HALF_MORNING });
    expect(canShorten(half)).toBe(false);
    expect(severalDays(half)).toBe(false);
    expect(canShorten({ ...half, half: AbsenceHalf.ABSENCE_HALF_DAY })).toBe(true);
  });
});

describe('the texts of an absence', () => {
  it('names the days with their weekday', () => {
    expect(shortDay(day(2026, 11, 17), 'de-CH')).toBe('Di, 17.11.2026');
    expect(shortDay(plusDays(day(2026, 12, 31), 3), 'de-CH')).toBe('So, 03.01.2027');
    expect(spanText(i18n, { firstDay: day(2026, 11, 17), lastDay: day(2026, 11, 17) })).toBe('Di, 17.11.2026');
    expect(spanText(i18n, absence())).toContain('"last":"Fr, 20.11.2026"');
  });

  it('joins what a change did, with a word only for a half-day', () => {
    const { firstDay, lastDay } = absence();
    const list = [
      { firstDay, lastDay: firstDay, half: AbsenceHalf.ABSENCE_HALF_DAY },
      { firstDay: lastDay, lastDay, half: AbsenceHalf.ABSENCE_HALF_AFTERNOON },
    ];
    expect(daysText(i18n, list)).toBe('Mo, 16.11.2026; Fr, 20.11.2026, absences.half.pm');
  });

  it('steps over the weekend', () => {
    expect(nextSchoolday(day(2026, 11, 20), 1)).toEqual(day(2026, 11, 23));
    expect(nextSchoolday(day(2026, 11, 23), -1)).toEqual(day(2026, 11, 20));
    expect(nextSchoolday(day(2026, 11, 18), 1)).toEqual(day(2026, 11, 19));
  });

  it('reads the day of a link', () => {
    expect(dayOfIso('2026-11-02')).toEqual(day(2026, 11, 2));
    expect([dayOfIso('2026-02-30'), dayOfIso(''), dayOfIso('x')]).toEqual([undefined, undefined, undefined]);
  });

  it("translates a built-in reason and keeps the school's own words", () => {
    expect(categoryText(i18n, absence().category)).toBe('absences.category.ILLNESS');
    expect(categoryText(i18n, { id: 'x', builtin: '', label: 'Zahnarzt' })).toBe('Zahnarzt');
    expect(categoryText(i18n, undefined)).toBe('');
  });

  it('has a word for every state', () => {
    const states = [1, 2, 3, 4, 5, 6].map((state) => stateLook({ state }).id);
    expect(states).toEqual(['active', 'requested', 'confirmed', 'declined', 'with-school', 'sent']);
  });
});
