import { signal } from '@angular/core';
import { describe, expect, it } from 'vitest';
import {
  HolidayFileEntry,
  HolidayFileState,
  NamedPlace,
  SchoolDate,
  SchoolPlace,
} from '../../../gen/schulkern/core/v1/dates';
import { parseCutoff } from '../settings/school-start-card';
import { DateDraft, dayChanged, wrongIn } from './date-form';
import { ticked } from './import.page';
import { spread, toggled } from './place-picker';
import { daysText, holdsFor, movedDays, placesText, timeText } from './words';

const at = (siteId: string, levelId = ''): SchoolPlace => ({ siteId, levelId });
const day = (year: number, month: number, d: number) => ({ year, month, day: d });
const i18n = {
  locale: signal('de-CH' as const),
  t: (key: string, params?: Record<string, string | number>) => `${key}${params ? JSON.stringify(params) : ''}`,
};
const sites: NamedPlace[] = [
  { id: 'l', name: 'Lernwil' },
  { id: 's', name: 'Spielhausen' },
];
const levels: NamedPlace[] = [
  { id: 'm', name: 'Mittelstufe' },
  { id: 'o', name: 'Oberstufe' },
];

describe('the words of a date', () => {
  it('names the weekday, and of several days the first and the last', () => {
    const text = (firstDay: SchoolDate['firstDay'], lastDay: SchoolDate['lastDay']) =>
      daysText(i18n, { firstDay, lastDay });
    expect(text(day(2027, 3, 4), day(2027, 3, 4))).toBe('Do, 04.03.2027');
    expect(text(day(2027, 5, 24), day(2027, 5, 28))).toBe('Mo, 24.05. – Fr, 28.05.2027');
    expect(text(day(2026, 12, 21), day(2027, 1, 1))).toBe('Mo, 21.12.2026 – Fr, 01.01.2027');
    expect(text(undefined, undefined)).toBe('');
  });

  it('names the days a moved date was announced for', () => {
    expect(movedDays({ movedFrom: undefined, movedFromLast: undefined })).toBe('');
    expect(movedDays({ movedFrom: day(2027, 3, 12), movedFromLast: day(2027, 3, 12) })).toBe('12.03.');
    expect(movedDays({ movedFrom: day(2027, 5, 24), movedFromLast: day(2027, 5, 28) })).toBe('24.05.–28.05.');
  });

  it('names the time, also with an open end', () => {
    expect(timeText(i18n, { startsAt: '19:00', endsAt: '21:00' })).toBe('19:00–21:00');
    expect(timeText(i18n, { startsAt: '18:00', endsAt: '' })).toBe('dates.from{"time":"18:00"}');
    expect(timeText(i18n, { startsAt: '', endsAt: '' })).toBe('');
  });

  it('names where it holds: other levels at each site, a school with one site its levels alone', () => {
    const text = (places: SchoolPlace[], of = sites) => placesText(i18n, places, of, levels);
    expect(text([])).toBe('dates.where.all');
    expect(text([at('l', 'o'), at('l', 'm'), at('s')])).toBe('Lernwil: Mittelstufe, Oberstufe · Spielhausen');
    expect(text([at('', 'm')])).toBe('Mittelstufe');
    expect(text([at('', 'm')], [])).toBe('Mittelstufe');
  });

  it('is on a narrowed list when it holds there', () => {
    expect(holdsFor([], at('l', 'm'))).toBe(true);
    expect(holdsFor([at('l', 'o')], at('l'))).toBe(true);
    expect(holdsFor([at('l', 'o')], at('l', 'm'))).toBe(false);
    expect(holdsFor([at('l', 'o')], at('s', 'o'))).toBe(false);
    expect(holdsFor([at('', 'o')], at('s', 'o'))).toBe(true);
  });
});

describe('the boxes of the sites and levels', () => {
  it('ticks a level or the whole site, never both', () => {
    let places = toggled([], 'l', 'm');
    places = toggled(places, 'l', 'o');
    places = toggled(places, 's', 'm');
    expect(places).toEqual([at('l', 'm'), at('l', 'o'), at('s', 'm')]);
    expect(toggled(places, 'l', 'm')).toEqual([at('s', 'm'), at('l', 'o')]);
    const whole = toggled(places, 'l', '');
    expect(whole).toEqual([at('s', 'm'), at('l')]);
    expect(toggled(whole, 'l', '')).toEqual([at('s', 'm')]);
    expect(toggled(whole, 'l', 'o')).toEqual([at('s', 'm'), at('l', 'o')]);
  });

  it('shows a level of every site at each of them, and in a school with one site the level alone', () => {
    expect(spread([at('', 'm'), at('s')], sites)).toEqual([at('l', 'm'), at('s', 'm'), at('s')]);
    expect(spread([at('l', 'm')], [sites[0]!])).toEqual([at('', 'm')]);
    expect(spread([], sites)).toBeNull();
  });

  it('takes the date of a site for one of the whole school once no other site is left', () => {
    expect(spread([at('l')], [sites[0]!])).toBeNull();
    expect(spread([at('l'), at('l', 'm')], [sites[0]!])).toBeNull();
  });

  it('names a place that is gone, shows it to nobody who narrows the list, and has no box for it', () => {
    const gone = { siteId: '', levelId: '', gone: 'Lernwil · Basisstufe' };
    expect(placesText(i18n, [gone], sites, levels)).toBe('Lernwil · Basisstufe');
    expect(holdsFor([gone], at('l'))).toBe(false);
    expect(holdsFor([gone], at(''))).toBe(true);
    expect(spread([gone], sites)).toEqual([]);
  });
});

describe('the form of a date', () => {
  const good: DateDraft = {
    kindId: 'k',
    title: 'Elternabend',
    from: '04.03.2027',
    to: '',
    startsAt: '19:00',
    endsAt: '21:00',
    place: '',
    note: '',
    places: null,
    teamOnly: false,
    draft: false,
  };
  it.each<[string, Partial<DateDraft>, object]>([
    ['nothing', {}, {}],
    ['no kind and no title', { kindId: '', title: ' ' }, { kindId: 'dates.error.kind', title: 'dates.error.title' }],
    ['no day', { from: '31.02.2027' }, { from: 'dates.error.day' }],
    ['a last day that is none', { to: 'x' }, { to: 'dates.error.day' }],
    ['a last day before the first', { to: '03.03.2027' }, { to: 'dates.error.order' }],
    ['an end without a start', { startsAt: '' }, { startsAt: 'dates.error.start' }],
    ['an end before the start', { endsAt: '18:00' }, { endsAt: 'dates.error.end' }],
    ['an earlier end on a later day', { endsAt: '16:00', to: '05.03.2027' }, {}],
    ['nowhere', { places: [] }, { places: 'dates.error.places' }],
  ])('says what is wrong: %s', (_, change, wrong) => {
    expect(wrongIn({ ...good, ...change }, false)).toEqual(wrong);
  });

  it('asks of a day off only its name and its days', () => {
    expect(wrongIn({ ...good, startsAt: '', places: [] }, true)).toEqual({});
  });
});

describe('the box *Termin verschieben*', () => {
  const stored = { id: 'd', draft: false, firstDay: day(2027, 3, 4), lastDay: day(2027, 3, 4) } as SchoolDate;
  const today = 20270111;
  it.each<[string, Partial<SchoolDate>, string, string, boolean]>([
    ['another day', {}, '11.03.2027', '', true],
    ['the same day', {}, '04.03.2027', '', false],
    ['the same day, typed as the last one too', {}, '04.03.2027', '04.03.2027', false],
    ['a day more', {}, '04.03.2027', '05.03.2027', true],
    ['a day that is none yet', {}, '4', '', false],
    ['a new date', { id: '' }, '11.03.2027', '', false],
    ['a draft', { draft: true }, '11.03.2027', '', false],
    ['over before and after', { firstDay: day(2027, 1, 4), lastDay: day(2027, 1, 4) }, '05.01.2027', '', false],
    ['caught up on', { firstDay: day(2027, 1, 4), lastDay: day(2027, 1, 4) }, '05.02.2027', '', true],
  ])('%s', (_, date, from, to, shown) => {
    expect(dayChanged({ ...stored, ...date }, { from, to }, today)).toBe(shown);
  });
});

it('ticks what the calendar file brings, never what the school decided itself', () => {
  const S = HolidayFileState;
  const states = [
    S.HOLIDAY_FILE_STATE_NEW,
    S.HOLIDAY_FILE_STATE_CHANGED,
    S.HOLIDAY_FILE_STATE_UNCHANGED,
    S.HOLIDAY_FILE_STATE_OWN,
    S.HOLIDAY_FILE_STATE_REMOVED,
  ];
  const entries = states.map((state, i) => ({ key: `${i}`, state }) as HolidayFileEntry);
  expect([...ticked(entries)]).toEqual(['0', '1']);
});

describe('the cut-off day of the canton', () => {
  it('takes a day that every year has', () => {
    expect(parseCutoff('31.07.')).toEqual({ day: 31, month: 7 });
    expect(parseCutoff(' 1. 8')).toEqual({ day: 1, month: 8 });
    for (const bad of ['', '31.04.', '29.02.', '31.07.2026', '7', '0.7.']) expect(parseCutoff(bad)).toBeUndefined();
  });
});
