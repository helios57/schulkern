import { EnrolmentStanding } from '../../../gen/schulkern/core/v1/people';
import type { I18n } from '../i18n/i18n';
import { dayTime, phases, range, running, share, unconfirmed } from './enrolment-card';

const day = (year: number, month: number, d: number) => ({ year, month, day: d });

const card = EnrolmentStanding.fromPartial({
  epochNumber: 2,
  firstDay: day(2026, 10, 26),
  lastDay: day(2026, 12, 18),
  enrolmentFirstDay: day(2026, 9, 28),
  enrolmentLastDay: day(2026, 10, 9),
  enrolmentClosesAt: '18:00',
  closingFirstDay: day(2026, 12, 14),
  closingLastDay: day(2026, 12, 18),
  phase: 1,
  students: 55,
  confirmed: 47,
});

describe('the epoch card of the dashboard', () => {
  it('writes a range as short as the days allow', () => {
    expect(range(day(2026, 9, 28), day(2026, 10, 9))).toBe('28.09.–09.10.2026');
    expect(range(day(2026, 10, 5), day(2026, 10, 9))).toBe('05.–09.10.2026');
    expect(range(day(2026, 12, 21), day(2027, 1, 1))).toBe('21.12.2026–01.01.2027');
    expect(range(undefined, day(2027, 1, 1))).toBe('');
  });

  it('writes the closing time with the weekday in the reader’s language', () => {
    expect(dayTime(day(2026, 10, 9), '18:00', 'de-CH')).toBe('Fr, 09.10., 18:00');
    expect(dayTime(day(2026, 10, 9), '18:00', 'en')).toBe('Fri, 09.10., 18:00');
    expect(dayTime(day(2026, 10, 9), '', 'de-CH')).toBe('Fr, 09.10.');
    expect(dayTime(day(2026, 10, 9), '18:00', 'de-CH', true)).toBe('Fr, 09.10.2026, 18:00');
    expect(dayTime(undefined, '18:00', 'de-CH')).toBe('');
  });

  it('lists the four phases and marks the one now', () => {
    const list = phases(card, 'de-CH');
    expect(list.map((p) => p.dates)).toEqual([
      '28.09.–09.10.2026',
      'Fr, 09.10.2026, 18:00',
      '26.10.–18.12.2026',
      '14.–18.12.2026',
    ]);
    expect(list.map((p) => p.now)).toEqual([true, false, false, false]);
    expect(phases(EnrolmentStanding.fromPartial({ ...card, phase: 0 }), 'de-CH').some((p) => p.now)).toBe(false);
  });

  it('counts what is not confirmed and the share that is', () => {
    expect(unconfirmed(card)).toBe(8);
    expect(share(card)).toBe(85);
    expect(share(EnrolmentStanding.fromPartial({}))).toBe(0);
  });

  it('marks the draw, the running epoch and the closing week as the phase now', () => {
    for (const [phase, index] of [
      [2, 1],
      [3, 2],
      [4, 3],
    ] as const) {
      const list = phases(EnrolmentStanding.fromPartial({ ...card, phase }), 'de-CH');
      expect(list.map((p) => p.now)).toEqual([0, 1, 2, 3].map((i) => i === index));
    }
  });

  it('names the running epoch beside the epoch being planned, and only then', () => {
    const i18n = {
      t: (key: string, p?: Record<string, unknown>) => `${key} ${p?.['n']} ${p?.['range']}`,
    } as unknown as I18n;
    expect(running(card, i18n)).toBe('');
    const closing = EnrolmentStanding.fromPartial({
      ...card,
      running: { epochNumber: 1, firstDay: day(2026, 8, 17), lastDay: day(2026, 10, 9), closingWeek: true },
    });
    expect(running(closing, i18n)).toBe('people.dashboard.epoch.running.closing 1 17.08.–09.10.2026');
    const plain = EnrolmentStanding.fromPartial({ ...closing, running: { ...closing.running!, closingWeek: false } });
    expect(running(plain, i18n)).toBe('people.dashboard.epoch.running.run 1 17.08.–09.10.2026');
  });
});
