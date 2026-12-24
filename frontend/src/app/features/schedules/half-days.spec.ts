import { ScheduleRequestState, ScheduleRule, ScheduleWarning } from '../../../gen/schulkern/schedules/v1/schedules';
import de from '../../../i18n/de-CH/schedules.json';
import type { I18n } from '../../core/i18n/i18n';
import {
  addDays,
  addedMiddays,
  changeText,
  count,
  countText,
  dayOf,
  isoDay,
  laterText,
  lostMiddays,
  middayOf,
  names,
  nextMonday,
  onlyMidday,
  switchedTo,
  thereAtMidday,
  toggled,
  UNTOUCHED,
  warningText,
  weekOn,
  weekRows,
  weekText,
  whole,
  withSwitches,
} from './half-days';

const texts = de as Record<string, string>;
const i18n: Pick<I18n, 't'> = {
  t: (key, params) =>
    (texts[key.slice('schedules.'.length)] ?? key).replace(/\{(\w+)\}/g, (_, name: string) =>
      String(params?.[name] ?? ''),
    ),
};
const LEO = '1111001010';

describe('the half-days of a week', () => {
  it('counts, switches and names them in the order of the week', () => {
    expect(count(LEO)).toBe(6);
    expect(toggled(LEO, 4)).toBe('1111101010');
    expect(toggled(LEO, 0)).toBe('0111001010');
    expect(names(i18n, LEO)).toBe(
      'Mo Vormittag, Di Vormittag, Di Nachmittag, Mi Vormittag, Do Vormittag, Do Nachmittag',
    );
    expect([countText(i18n, 1), countText(i18n, 6)]).toEqual(['1 Halbtag', '6 Halbtage']);
  });

  it('shows what a change adds, takes away and keeps', () => {
    const [mornings, afternoons] = weekRows(LEO, '1111101000');
    expect(mornings!.cells.map((c) => c.state)).toEqual(['on', 'on', 'on', 'on', 'new']);
    expect(afternoons!.cells.map((c) => c.state)).toEqual(['off', 'on', 'off', 'gone', 'off']);
    expect(afternoons!.cells.map((c) => c.index)).toEqual([5, 6, 7, 8, 9]);
    expect(changeText(i18n, LEO, '1111101000', true)).toBe('dazu: Fr Vormittag · weg: Do Mittag, Do Nachmittag');
    expect(changeText(i18n, LEO, LEO, true)).toBe('keine Änderung');
  });

  it('says which rule a change does not follow', () => {
    const w = (part: Partial<ScheduleWarning>) => warningText(i18n, ScheduleWarning.fromPartial(part));
    expect(w({ rule: ScheduleRule.SCHEDULE_RULE_BELOW_MINIMUM, halfDays: 4, minimum: 5 })).toBe(
      '4 Halbtage liegen unter dem Minimum von 5 Halbtagen.',
    );
    expect(w({ rule: ScheduleRule.SCHEDULE_RULE_BELOW_MINIMUM, halfDays: 1, minimum: 5 })).toBe(
      '1 Halbtag liegt unter dem Minimum von 5 Halbtagen.',
    );
    expect(
      w({ rule: ScheduleRule.SCHEDULE_RULE_MANDATORY_MISSING, missing: '0000000010', levelName: 'Primarschule' }),
    ).toBe('Ein Pflicht-Halbtag der Stufe Primarschule fehlt: Do Nachmittag.');
    expect(
      w({ rule: ScheduleRule.SCHEDULE_RULE_MANDATORY_MISSING, missing: '1000000010', levelName: 'Primarschule' }),
    ).toBe('Pflicht-Halbtage der Stufe Primarschule fehlen: Mo Vormittag, Do Nachmittag.');
    const earliest = { year: 2026, month: 11, day: 2 };
    expect(w({ rule: ScheduleRule.SCHEDULE_RULE_NOTICE, noticeDays: 28, earliest })).toBe(
      'Eine Änderung braucht 28 Tage Vorlauf. Rechtzeitig ist sie ab 02.11.2026.',
    );
    expect(w({ rule: ScheduleRule.SCHEDULE_RULE_NOT_EPOCH_START, earliest })).toBe(
      'Eine Änderung beginnt mit einer Epoche. Die nächste beginnt am 02.11.2026.',
    );
    expect(w({})).toBe('');
  });

  it('keeps every switched half-day on whatever week holds', () => {
    // Friday morning on, then Thursday afternoon off.
    const one = switchedTo(LEO, UNTOUCHED, '1111101010');
    const two = switchedTo(LEO, one, '1111101000');
    expect([one, two]).toEqual(['----1-----', '----1---0-']);
    expect(withSwitches(LEO, two)).toBe('1111101000');
    // A week that has Friday morning already changes nothing about the wish; back on the first week it is there again.
    expect(withSwitches('1111101010', two)).toBe('1111101000');
    expect(withSwitches(LEO, two)).toBe('1111101000');
    // Switched back as it was, it is no wish any more.
    expect(switchedTo(LEO, two, '1111001000')).toBe('--------0-');
  });

  it('reads and writes days', () => {
    const day = { year: 2026, month: 10, day: 5 };
    expect(isoDay(day)).toBe('2026-10-05');
    expect(dayOf('2026-10-05')).toEqual(day);
    expect([dayOf(''), isoDay(undefined)]).toEqual([undefined, '']);
    expect(addDays({ year: 2026, month: 11, day: 1 }, -1)).toEqual({ year: 2026, month: 10, day: 31 });
    // The 5th of October 2026 is a Monday: the next one is a week later; from a Sunday it is the day after.
    expect(isoDay(nextMonday(day))).toBe('2026-10-12');
    expect(isoDay(nextMonday({ year: 2026, month: 10, day: 11 }))).toBe('2026-10-12');
  });

  it('reads a whole number in a range', () => {
    expect([whole('5', 1, 10), whole(' 10 ', 1, 10), whole('0', 0, 365)]).toEqual([5, 10, 0]);
    expect(['11', '0', '', '4.5', '-1', 'x'].map((t) => whole(t, 1, 10))).toEqual(Array(6).fill(undefined));
  });
});

describe('the midday of a week', () => {
  // Monday has the morning alone, Tuesday the whole day, Friday nothing.
  const week = (added: string) => weekText(LEO, added);

  it('is included with both half-days, added with one, and never alone', () => {
    expect([0, 1, 2, 3, 4].map((day) => middayOf(week(''), day))).toEqual([
      'free',
      'included',
      'free',
      'included',
      'none',
    ]);
    const there = (w: string) => [0, 1, 2, 3, 4].map((day) => thereAtMidday(w, day));
    expect(there(week(''))).toEqual([false, true, false, true, false]);
    expect(there(week('10000'))).toEqual([true, true, false, true, false]);
    // What the half-days cannot have is not there and never sent.
    expect(there(week('01001'))).toEqual([false, true, false, true, false]);
    expect(addedMiddays(week('11011'))).toBe('10000');
    expect(count(week('11111'))).toBe(6);
  });

  it('goes with the last half-day of its day and comes back with it', () => {
    const added = week('10000');
    const gone = toggled(added, 0);
    expect(lostMiddays(added, added)).toEqual([]);
    expect(lostMiddays(added, gone)).toEqual(['schedules.day.1']);
    expect(addedMiddays(gone)).toBe('00000');
    expect(addedMiddays(toggled(gone, 0))).toBe('10000');
    // The second half-day of the day includes it: nothing is lost.
    expect(lostMiddays(added, toggled(added, 5))).toEqual([]);
    // The whole Tuesday loses its afternoon and the included midday with it, until somebody adds the midday to the morning.
    const morning = toggled(week(''), 6);
    expect(lostMiddays(week(''), morning)).toEqual(['schedules.day.2']);
    expect(lostMiddays(week(''), toggled(morning, 11))).toEqual([]);
    // Whoever takes back an added midday herself lost none.
    expect(lostMiddays(added, week(''))).toEqual([]);
    expect(addedMiddays(toggled(added, 5))).toBe('00000');
  });

  it('stands in the words of a change only when it is new or goes', () => {
    expect(changeText(i18n, week(''), week('10000'), true)).toBe('dazu: Mo Mittag');
    expect(changeText(i18n, week('10000'), week(''), true)).toBe('weg: Mo Mittag');
    // The whole Monday from now on: the midday was there already and stays.
    expect(changeText(i18n, week('10000'), toggled(week('10000'), 5), true)).toBe('dazu: Mo Nachmittag');
    expect(changeText(i18n, week('10000'), toggled(week('10000'), 0), true)).toBe('weg: Mo Vormittag, Mo Mittag');
    expect(changeText(i18n, week('10000'), week('10000'), true)).toBe('keine Änderung');
  });

  it('names an included midday that falls away with one of the two half-days', () => {
    expect(changeText(i18n, week(''), toggled(week(''), 6), true)).toBe('weg: Di Mittag, Di Nachmittag');
    expect(changeText(i18n, week(''), toggled(toggled(week(''), 6), 11), true)).toBe('weg: Di Nachmittag');
  });

  it('is named by no change in a school that has none', () => {
    expect(changeText(i18n, week('10000'), toggled(week('10000'), 0), false)).toBe('weg: Mo Vormittag');
    expect(changeText(i18n, week(''), toggled(week(''), 6), false)).toBe('weg: Di Nachmittag');
    expect(changeText(i18n, week(''), week('10000'), false)).toBe('keine Änderung');
    expect(changeText(i18n, week('10000'), week('10000'), false)).toBe('keine Änderung');
  });

  it('is all of a request when its wish touches no half-day, whatever another request has brought meanwhile', () => {
    const [asked, approved] = [
      ScheduleRequestState.SCHEDULE_REQUEST_STATE_SUBMITTED,
      ScheduleRequestState.SCHEDULE_REQUEST_STATE_APPROVED,
    ];
    const none = { beforeMiddays: '00000', afterMiddays: '00000' };
    const monday = { beforeMiddays: '00000', afterMiddays: '10000' };
    expect(onlyMidday({ state: asked, before: LEO, after: LEO, ...monday })).toBe(true);
    expect(onlyMidday({ state: asked, before: LEO, after: '1111101010', ...monday })).toBe(false);
    // An approved one holds the weeks of that moment: a midday that it brought, or a half-day that was there already.
    expect(onlyMidday({ state: approved, before: LEO, after: LEO, ...monday })).toBe(true);
    expect(onlyMidday({ state: approved, before: LEO, after: LEO, ...none })).toBe(false);
  });

  it('names the day of a change that begins later than it was asked for', () => {
    const d = (month: number, day: number) => ({ year: 2026, month, day });
    expect(laterText(i18n, 'dazu: Fr Vormittag', d(10, 19), d(11, 2))).toBe('dazu: Fr Vormittag, erst ab 02.11.2026');
    expect(laterText(i18n, 'dazu: Fr Vormittag', d(10, 19), d(10, 19))).toBe('dazu: Fr Vormittag');
    expect(laterText(i18n, 'dazu: Fr Vormittag', d(10, 19), undefined)).toBe('dazu: Fr Vormittag');
  });

  it('is a row between the others in a school that has one', () => {
    expect(weekRows(week('')).map((r) => r.label)).toEqual(['schedules.morning', 'schedules.afternoon']);
    const rows = weekRows(week(''), week('10000'), true);
    expect(rows.map((r) => r.label)).toEqual(['schedules.morning', 'schedules.midday', 'schedules.afternoon']);
    expect(rows[1]!.cells.map((c) => c.state)).toEqual(['new', 'on', 'off', 'on', 'off']);
  });

  it('comes with the week of the day', () => {
    const d = (day: number) => ({ year: 2027, month: 1, day });
    const period = (from: number, through: number, added: string) => ({
      from: d(from),
      through: d(through),
      halfDays: LEO,
      addedMiddays: added,
      unset: false,
    });
    const schedule = { current: period(1, 10, '00000'), upcoming: [period(11, 31, '10000')] };
    expect(weekOn(schedule, '2027-01-10')).toBe(week('00000'));
    expect(weekOn(schedule, '2027-01-11')).toBe(week('10000'));
    expect(weekOn(schedule, '2027-02-01')).toBeUndefined();
  });
});
