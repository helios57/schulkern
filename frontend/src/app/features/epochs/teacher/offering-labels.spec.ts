import type { I18n } from '../../../core/i18n/i18n';
import { OfferingEffect } from '../../../../gen/schulkern/epochs/v1/catalog';
import { Offering } from '../../../../gen/schulkern/epochs/v1/offerings';
import { artLabel, colourOf, dayOfDate, droppedWeeks, effectText, summaryText, weekDates } from './offering-labels';

const i18n = {
  t: (key: string, params?: Readonly<Record<string, string | number>>) =>
    params ? `${key}${JSON.stringify(params)}` : key,
} as unknown as I18n;

describe('the week programme labels', () => {
  it('names the weekday of every date, also of a weekend on which an enrolment window ends', () => {
    // Monday 18.01.2027 to Sunday 24.01.2027.
    const week = [18, 19, 20, 21, 22, 23, 24].map((day) => dayOfDate({ year: 2027, month: 1, day }));
    expect(week).toEqual([1, 2, 3, 4, 5, 6, 7].map((n) => `modules.day.${n}`));
  });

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

describe('the line before a change of a released offering is saved', () => {
  const offering = Offering.fromPartial({
    roomName: 'Werkraum',
    startsAt: '13:30',
    endsAt: '15:45',
    fields: { weekday: 2, firstWindow: 4, lastWindow: 5 },
  });
  const effect = (e: Partial<OfferingEffect>) => OfferingEffect.fromPartial(e);

  it('says nothing without enrolments or a preview', () => {
    expect(effectText(i18n, undefined, offering)).toBe('');
    expect(effectText(i18n, effect({ enrolments: 0, notifies: true }), offering)).toBe('');
  });

  it('names who is told, one or many, and the plans that get a double booking', () => {
    expect(effectText(i18n, effect({ enrolments: 1, notifies: true }), offering)).toBe(
      'modules.offer.effect.one{"n":1}',
    );
    expect(effectText(i18n, effect({ enrolments: 11, notifies: true, clashPlans: 1 }), offering)).toBe(
      'modules.offer.effect.many{"n":11} modules.offer.effect.clash.one{"n":1}',
    );
    expect(effectText(i18n, effect({ enrolments: 11, notifies: true, clashPlans: 3 }), offering)).toBe(
      'modules.offer.effect.many{"n":11} modules.offer.effect.clash.many{"n":3}',
    );
  });

  it('says that nobody is told when only the topic or the places change, with what stands now', () => {
    expect(effectText(i18n, effect({ enrolments: 11, notifies: false }), offering)).toBe(
      'modules.offer.effect.quiet.many{"n":11,"slot":"modules.day.2 13:30–15:45","room":"Werkraum"}',
    );
  });
});

describe('the time line of an offering', () => {
  const o = Offering.fromPartial({
    startsAt: '08:15',
    endsAt: '09:45',
    gridName: 'Spielhausen',
    fields: { weekday: 4, groupLabel: 'G1' },
  });

  it('names the grid after the time from two grids on only', () => {
    expect(summaryText(i18n, o)).toBe('G1 · modules.day.4 08:15–09:45');
    expect(summaryText(i18n, o, true)).toBe('G1 · modules.day.4 08:15–09:45 · Spielhausen');
  });

  it('names the grid of an offering without a fixed time too', () => {
    const none = Offering.fromPartial({ gridName: 'Spielhausen', fields: { noFixedTime: true } });
    expect(summaryText(i18n, none, true)).toBe('modules.offer.noFixedTime · Spielhausen');
    expect(summaryText(i18n, none)).toBe('modules.offer.noFixedTime');
  });
});

describe('the Art of an offering (slice 2D.11)', () => {
  it('shows the label of its Art, else the built-in one', () => {
    expect(artLabel({ typeLabel: 'Werkstatt' }, 'Treffpunkt')).toBe('Werkstatt');
    expect(artLabel({ typeLabel: '' }, 'Treffpunkt')).toBe('Treffpunkt');
  });

  it('takes the colour of its Art before the one of its subject', () => {
    expect(colourOf({ typeColour: 5, subjectColour: 9 })).toBe(5);
    expect(colourOf({ typeColour: 0, subjectColour: 9 })).toBe(9);
    expect(colourOf({ typeColour: 0, subjectColour: 0 })).toBe(0);
  });
});
