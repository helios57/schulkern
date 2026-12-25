import { DayPart, StaffPlaces, StaffPlan, StaffPresence, StaffWeek } from '../../../gen/schulkern/core/v1/staff_plan';
import de from '../../../i18n/de-CH/staff.json';
import type { I18n } from '../i18n/i18n';
import {
  absenceText,
  belongs,
  cellText,
  count,
  draftOf,
  mondayOf,
  onDay,
  partsOf,
  placeText,
  planOn,
  replaced,
  slotsOf,
} from './week';

const texts = de as Record<string, string>;
const i18n: Pick<I18n, 't'> = { t: (key) => texts[key.slice('staff.'.length)] ?? key };
const [AM, MID, PM] = [DayPart.DAY_PART_MORNING, DayPart.DAY_PART_MIDDAY, DayPart.DAY_PART_AFTERNOON];
const day = (d: number, month = 1) => ({ year: 2027, month, day: d });
const MONDAY = day(11);
const places: StaffPlaces = StaffPlaces.fromPartial({
  sites: [
    { id: 'l', name: 'Lernwil' },
    { id: 's', name: 'Spielhausen' },
  ],
  levels: [{ id: 'os', name: 'Orientierungsschule' }],
  hasMidday: true,
});
const at = (d: number, part: DayPart, extra: Partial<StaffPresence> = {}) =>
  StaffPresence.fromPartial({ day: day(d), part, there: true, siteId: 'l', levelId: 'os', ...extra });
const week = (...presences: StaffPresence[]) =>
  StaffWeek.fromPartial({ person: { id: 'p', firstName: 'Petra', lastName: 'Lang' }, presences });

describe('the week of an adult', () => {
  it('starts on the Monday of its day, and on the next one from a weekend', () => {
    expect([day(11), day(13), day(15), day(16), day(17)].map(mondayOf)).toEqual([
      day(11),
      day(11),
      day(11),
      day(18),
      day(18),
    ]);
    expect(partsOf(places)).toEqual([AM, MID, PM]);
    expect(partsOf({ ...places, hasMidday: false })).toEqual([AM, PM]);
  });

  it('says in a cell what is there, what differs, what is elsewhere and who is away', () => {
    const cell = (...p: StaffPresence[]) => cellText(i18n, places, p, 'l');
    expect(cell()).toBe('');
    expect(cell(at(11, AM), at(11, MID))).toBe('V M');
    expect(cell(at(12, AM), at(12, PM, { siteId: 's', levelId: '', differs: true }))).toBe('V · N* Spielhausen');
    expect(cell(at(13, AM, { there: false, away: true }), at(13, PM, { there: false, away: true }))).toBe('V N weg');
    expect(cell(at(13, AM, { there: false, differs: true }))).toBe('V* nicht da');
  });

  it('counts who is there at a site, never who is away or elsewhere', () => {
    const weeks = [
      week(at(11, AM), at(12, AM, { there: false, away: true })),
      week(at(11, AM, { levelId: '' })),
      week(at(11, AM, { siteId: 's' })),
    ];
    expect(count(weeks, MONDAY, 0, AM, '', '')).toBe(3);
    expect(count(weeks, MONDAY, 0, AM, 'l', '')).toBe(2);
    expect(count(weeks, MONDAY, 0, AM, 'l', 'os')).toBe(1);
    expect(count(weeks, MONDAY, 1, AM, '', '')).toBe(0);
    expect(count(weeks, MONDAY, 0, PM, '', '')).toBe(0);
    expect(onDay(weeks[0], MONDAY, 1)).toHaveLength(1);
  });

  it('belongs to the site at which she is planned, also while she is away', () => {
    expect(belongs(week(at(11, AM)), 'l', '')).toBe(true);
    expect(belongs(week(at(11, AM)), 's', '')).toBe(false);
    expect(belongs(week(at(11, AM)), 'l', 'x')).toBe(false);
    expect(belongs(week(at(11, AM, { there: false, away: true })), 'l', 'os')).toBe(true);
    expect(belongs(week(at(11, AM, { there: false, differs: true, siteId: '' })), 'l', '')).toBe(false);
    // Somebody without a login who has no week yet stands at her site, so nobody forgets her.
    const nina = StaffWeek.fromPartial({ person: { id: 'n', siteId: 'l', lastDay: day(29) } });
    expect([belongs(nina, 'l', ''), belongs(nina, 's', ''), belongs(nina, '', '')]).toEqual([true, false, true]);
    // Whoever is planned nowhere, but is away, stands at every site; whose week begins later at another one does not.
    const lea = StaffWeek.fromPartial({
      person: { id: 'a' },
      absences: [{ id: 'x', firstDay: day(13), lastDay: day(13) }],
    });
    expect([belongs(lea, 'l', ''), belongs(lea, 's', ''), belongs(lea, 'l', 'os')]).toEqual([true, true, false]);
    const tim = StaffWeek.fromPartial({
      person: { id: 't' },
      plans: [{ from: day(11) }, { from: day(18), slots: [{ weekday: 1, part: AM, siteId: 's' }] }],
    });
    expect(belongs(tim, 'l', '')).toBe(false);
  });

  it('names a place and the days of an absence', () => {
    expect(placeText(i18n, places, 'l', 'os')).toBe('Lernwil, Orientierungsschule');
    expect(placeText(i18n, places, 's', '')).toBe('Spielhausen, Ganzer Standort');
    expect(placeText(i18n, places, 'l', 'os', false)).toBe('Orientierungsschule');
    expect(placeText(i18n, { ...places, sites: places.sites.slice(0, 1) }, 'l', '')).toBe('Ganzer Standort');
    const a = { id: 'a', firstDay: day(13), lastDay: day(15), parts: [AM, MID, PM], version: 1n };
    expect(absenceText(i18n, a, places)).toBe('13.01.2027–15.01.2027');
    expect(absenceText(i18n, { ...a, lastDay: day(13), parts: [AM, PM] }, places)).toBe(
      '13.01.2027 (Vormittag, Nachmittag)',
    );
    expect(absenceText(i18n, { ...a, lastDay: day(13), parts: [AM, PM] }, { ...places, hasMidday: false })).toBe(
      '13.01.2027',
    );
  });
});

describe('the form of a plan', () => {
  const plan = (from: ReturnType<typeof day>, ...slots: [number, DayPart, string, string][]) =>
    StaffPlan.fromPartial({
      from,
      slots: slots.map(([weekday, part, siteId, levelId]) => ({ weekday, part, siteId, levelId })),
    });

  it('takes the place of most parts for the week and gives back every part as it was', () => {
    const p = plan(day(11), [1, AM, 'l', 'os'], [1, PM, 's', ''], [2, AM, 'l', 'os'], [3, MID, 'l', 'os']);
    const d = draftOf(p, '');
    expect([d.siteId, d.levelId, d.other]).toEqual(['l', 'os', { '1.3': 's|' }]);
    expect(slotsOf(d)).toEqual(p.slots);
    expect(draftOf(undefined, 'l')).toEqual({ siteId: 'l', levelId: '', on: [], other: {} });
    // Another level for the week moves the parts that have no place of their own.
    expect(slotsOf({ ...d, levelId: '' }).map((s) => s.levelId)).toEqual(['', '', '', '']);
    expect(slotsOf({ ...d, siteId: 's' }).map((s) => s.siteId)).toEqual(['s', 's', 's', 's']);
  });

  it('knows which plan holds on a day and which a save replaces', () => {
    const w = StaffWeek.fromPartial({ plans: [plan(day(11), [1, AM, 'l', '']), plan(day(1, 2)), plan(day(1, 3))] });
    expect(planOn(w, day(10))).toBeUndefined();
    expect(planOn(w, day(31))?.from).toEqual(day(11));
    expect(planOn(w, day(1, 2))?.from).toEqual(day(1, 2));
    expect(replaced(w, day(11))).toEqual(['01.02.2027', '01.03.2027']);
    expect(replaced(w, day(1, 2))).toEqual(['01.03.2027']);
    expect(replaced(w, day(2, 3))).toEqual([]);
    expect(replaced(undefined, day(1))).toEqual([]);
  });
});
