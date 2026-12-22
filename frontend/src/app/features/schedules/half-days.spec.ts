import { ScheduleRule, ScheduleWarning } from '../../../gen/schulkern/schedules/v1/schedules';
import de from '../../../i18n/de-CH/schedules.json';
import type { I18n } from '../../core/i18n/i18n';
import {
  addDays,
  changeText,
  count,
  countText,
  dayOf,
  isoDay,
  names,
  nextMonday,
  switchedTo,
  toggled,
  UNTOUCHED,
  warningText,
  weekRows,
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
    expect(changeText(i18n, LEO, '1111101000')).toBe('dazu: Fr Vormittag · weg: Do Nachmittag');
    expect(changeText(i18n, LEO, LEO)).toBe('keine Änderung');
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
