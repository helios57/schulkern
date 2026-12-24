import { TestBed } from '@angular/core/testing';
import { DayPart, StaffPlaces } from '../../../gen/schulkern/core/v1/staff_plan';
import { Visit } from '../../../gen/schulkern/core/v1/visits';
import { I18n } from '../i18n/i18n';
import { OWN_WORDS, checkVisit, visitDraft, whenText, whereText } from './visit-form';
import { visitsDictionary } from './visits.i18n';

const [AM, MID, PM] = [DayPart.DAY_PART_MORNING, DayPart.DAY_PART_MIDDAY, DayPart.DAY_PART_AFTERNOON];
const today = { year: 2027, month: 1, day: 11 };
const places: StaffPlaces = {
  sites: [
    { id: 'l', name: 'Lernwil' },
    { id: 's', name: 'Spielhausen' },
  ],
  levels: [{ id: 'o', name: 'Orientierungsschule' }],
  hasMidday: true,
};
const sara = Visit.fromPartial({
  id: 'v',
  version: 2n,
  day: { year: 2027, month: 1, day: 14 },
  siteId: 'l',
  levelId: 'o',
  parts: [AM, MID],
  firstName: 'Sara',
  lastName: 'Wenger',
  kindId: 'k',
  eats: true,
});

describe('the form of a visit', () => {
  it('begins today at the first site, and brings back what was saved', () => {
    expect(visitDraft(undefined, today, places)).toMatchObject({ id: '', day: '11.01.2027', siteId: 'l', parts: [AM] });
    expect(checkVisit(visitDraft(sara, today, places), today).visit).toEqual(sara);
    const own = { ...sara, kindId: '', remark: 'Feuerlöscher' };
    expect(visitDraft(own, today, places).kind).toBe(OWN_WORDS);
    expect(checkVisit(visitDraft(own, today, places), today).visit).toEqual(own);
  });

  it('names what is wrong, and drops own words for a kind of the school', () => {
    const d = visitDraft(sara, today, places);
    const errors = (patch: object) => Object.keys(checkVisit({ ...d, ...patch }, today).errors);
    expect(errors({ firstName: ' ', lastName: '' })).toEqual(['firstName', 'lastName']);
    expect(errors({ day: '10.01.2027' })).toEqual(['day']);
    expect(errors({ day: '30.02.2027' })).toEqual(['day']);
    expect(errors({ day: '11.01.2027' })).toEqual([]);
    expect(errors({ parts: [] })).toEqual(['parts']);
    expect(errors({ kind: OWN_WORDS, remark: ' ' })).toEqual(['remark']);
    expect(checkVisit({ ...d, remark: 'alt', parts: [PM, AM] }, today).visit).toMatchObject({
      remark: '',
      parts: [AM, PM],
    });
  });

  it('says when, what about and where', async () => {
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('visits', visitsDictionary);
    expect(whenText(i18n, sara, [{ id: 'k', name: 'Schnuppern', removed: false }])).toBe(
      'Vormittag und Mittag, Schnuppern, isst mit',
    );
    expect(whenText(i18n, { ...sara, kindId: '', eats: false, parts: [PM] }, [])).toBe('Nachmittag');
    expect(whereText(i18n, sara, places)).toBe('Lernwil, Orientierungsschule');
    expect(whereText(i18n, { ...sara, levelId: '' }, places)).toBe('Lernwil, ganzer Standort');
    expect(whereText(i18n, { ...sara, siteId: '', levelId: '' }, { sites: [], levels: [], hasMidday: false })).toBe('');
  });
});
