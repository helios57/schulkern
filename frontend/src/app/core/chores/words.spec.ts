import { TestBed } from '@angular/core/testing';
import { GrpcError } from 'nggorpc';
import {
  Chore,
  ChoreAssignment,
  ChoreChecking,
  ChoreClass,
  ChorePeriod,
  ChorePupil,
  ChoreRules,
} from '../../../gen/schulkern/core/v1/chores';
import { DayPart } from '../../../gen/schulkern/core/v1/staff_plan';
import { I18n } from '../i18n/i18n';
import { choreDraft, choreErrors, choreOf } from './chore-items';
import { withPeriod } from './chore-rules.page';
import { choresDictionary } from './chores.i18n';
import {
  choreLine,
  chosenList,
  dayOf,
  isoOf,
  nextWeekday,
  refusalKey,
  refusalOf,
  remark,
  weekNumber,
  whenText,
} from './words';

const day = (year: number, month: number, d: number) => ({ year, month, day: d });

async function german(): Promise<I18n> {
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('chores', choresDictionary);
  return i18n;
}

describe('the words of the chores', () => {
  it('says when a chore is done and how many it takes, and nothing for what goes without saying', async () => {
    const i18n = await german();
    const line = (c: Partial<Chore>) => choreLine(i18n, Chore.fromPartial({ weekdays: [1, 2, 3, 4, 5], ...c }));
    expect(line({})).toBe('');
    expect(line({ weekdays: [3], parts: [DayPart.DAY_PART_MIDDAY], seats: 1 })).toBe('Mi · Mittag · 1 Kind');
    expect(line({ weekdays: [1, 5], seats: 3, extra: true })).toBe('Mo und Fr · 3 Kinder · Zusatz');
    expect(line({ standsIn: true })).toBe('springt ein');
  });

  it('says who comes, goes and is not ticked yet', async () => {
    const i18n = await german();
    expect(remark(i18n, ChorePupil.fromPartial({ comes: '10:00', leaves: '12:00' }), true, true)).toBe(
      'kommt um 10:00, geht um 12:00, noch nicht abgehakt',
    );
    expect(remark(i18n, ChorePupil.fromPartial({}), false, true)).toBe('');
    const has = ChorePupil.fromPartial({ today: ['Oben', 'Küche'] });
    expect(remark(i18n, has, false, true)).toBe('heute: Oben und Küche');
    expect(remark(i18n, has, false, false)).toBe('an diesem Tag: Oben und Küche');
  });

  it('says for when a chore is given', async () => {
    const i18n = await german();
    const when = (a: object) => whenText(i18n, ChoreAssignment.fromPartial(a));
    expect(when({ firstWeek: day(2026, 10, 5), lastWeek: day(2026, 10, 26) })).toBe('Wochen 41 bis 44');
    expect(when({ firstWeek: day(2026, 10, 5), lastWeek: day(2026, 10, 5) })).toBe('Woche 41');
    expect(when({ day: day(2027, 1, 11) })).toBe('Montag, 11.01.2027');
    expect(when({ term: { id: 't', number: 3 } })).toBe('Epoche 3');
    expect(when({})).toBe('');
  });

  it('counts the weeks as the calendar does and steps over the weekend', () => {
    expect([day(2026, 12, 28), day(2027, 1, 4), day(2026, 9, 21)].map(weekNumber)).toEqual([53, 1, 39]);
    expect(nextWeekday(day(2027, 1, 15), 1)).toEqual(day(2027, 1, 18));
    expect(nextWeekday(day(2027, 1, 18), -1)).toEqual(day(2027, 1, 15));
  });

  it('writes a day into the address and reads it back', () => {
    expect(isoOf(day(2027, 1, 5))).toBe('2027-01-05');
    expect(dayOf('2027-01-05')).toEqual(day(2027, 1, 5));
    expect([dayOf(null), dayOf('gestern'), isoOf(undefined)]).toEqual([undefined, undefined, null]);
  });

  it('knows why something was refused, and that something has changed', () => {
    expect(refusalKey('holiday_week')).toBe('chores.error.holidayWeek');
    expect(refusalKey('archived')).toBe('chores.error.changed');
    expect(refusalOf(new GrpcError(9, 'week_over'))).toBe('chores.error.weekOver');
    expect(refusalOf(new Error('week_over'))).toBe('chores.error.save');
  });
});

describe('the list the page opens', () => {
  const list = (classId: string, siteId: string, levelId: string, own = false) =>
    ChoreClass.fromPartial({
      classId,
      name: classId,
      siteId,
      siteName: siteId,
      own,
      rules: { levelId, levelName: levelId },
    });
  const all = [list('a', 'l', 'p'), list('b', 'l', 'p', true), list('', 's', 'o'), list('', 'l', 'o')];
  const none = { siteId: '', levelId: '' };

  it('is her own until she chooses, and narrows the levels to those of the site', () => {
    const c = chosenList(all, none, '');
    expect([c.list?.classId, c.place]).toEqual(['b', { siteId: 'l', levelId: 'p' }]);
    expect(c.levels.map((l) => l.id)).toEqual(['p', 'o']);
    expect(chosenList(all, { siteId: 's', levelId: 'p' }, '').place).toEqual({ siteId: 's', levelId: 'o' });
    expect(chosenList(all, none, 'a').list?.classId).toBe('a');
    expect(chosenList(all, { siteId: 'gone', levelId: 'gone' }, 'gone').list?.classId).toBe('b');
    expect(chosenList([], none, '').list).toBeUndefined();
  });
});

describe('the form of a chore', () => {
  it('brings back what was saved, and says what is wrong', () => {
    const chore = Chore.fromPartial({ id: 'c', version: 3n, name: 'Küche', weekdays: [1, 3], seats: 2, extra: true });
    expect(choreOf(choreDraft(chore))).toEqual(chore);
    const errors = (patch: object) => Object.keys(choreErrors({ ...choreDraft(chore), ...patch }));
    expect(errors({})).toEqual([]);
    expect(errors({ name: 'ä'.repeat(60) })).toEqual([]);
    expect(choreErrors({ ...choreDraft(chore), name: 'a'.repeat(61) }).name).toBe('chores.error.nameLong');
    expect(errors({ name: ' ', weekdays: [], seats: '31' })).toEqual(['name', 'weekdays', 'seats']);
    expect(errors({ seats: '' })).toEqual([]);
  });
});

describe('the rules of a level', () => {
  it('drops the check and the making up that do not fit another period', () => {
    const daily = ChoreRules.fromPartial({
      period: ChorePeriod.CHORE_PERIOD_DAY,
      checking: ChoreChecking.CHORE_CHECKING_DAILY,
      again: true,
    });
    const to = (period: ChorePeriod) => {
      const r = withPeriod(daily, period);
      return [r.checking, r.again];
    };
    expect(to(ChorePeriod.CHORE_PERIOD_DAY)).toEqual([ChoreChecking.CHORE_CHECKING_DAILY, true]);
    expect(to(ChorePeriod.CHORE_PERIOD_EPOCH)).toEqual([ChoreChecking.CHORE_CHECKING_NONE, false]);
    expect(to(ChorePeriod.CHORE_PERIOD_WEEKS)).toEqual([ChoreChecking.CHORE_CHECKING_WEEKLY, false]);
  });
});
