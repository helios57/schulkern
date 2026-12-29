import { Offering } from '../../../../gen/schulkern/epochs/v1/offerings';
import type { I18n } from '../../../core/i18n/i18n';
import { cancelConsequences, percent, placesState, rulesText, underFilled } from './enrolments';

const i18n = {
  t: (key: string, params?: Record<string, string | number>) =>
    params ? `${key}(${Object.values(params).join(',')})` : key,
} as unknown as I18n;

const limited = (patch: Partial<Offering>, min = 0): Offering =>
  Offering.fromPartial({ ...patch, fields: { maxParticipants: 8, minParticipants: min } });

describe('the enrolment overview', () => {
  it('names the state of a limited offering', () => {
    const drawn = placesState(limited({ drawn: true, lottery: true, enrolled: 8, waitlisted: 3 }));
    expect(drawn).toMatchObject({ key: 'epochs.enrol.state.drawn', params: { n: 8, w: 3 }, count: 8, max: 8 });
    // Settled without a draw (everyone fitted): enough for all, not a draw result.
    expect(placesState(limited({ drawn: true, enrolled: 5 }))).toMatchObject({
      key: 'epochs.enrol.state.enough',
      count: 5,
    });
    expect(placesState(limited({ requested: 11 }))).toMatchObject({ key: 'epochs.catalog.hint.draw', count: 11 });
    expect(placesState(limited({ enrolled: 1, requested: 1 }, 6))).toMatchObject({
      key: 'epochs.catalog.hint.low',
      tone: 'warn',
    });
    expect(placesState(limited({ requested: 5 }, 2))).toMatchObject({ key: 'epochs.enrol.state.enough', tone: 'ok' });
  });

  it('draws the meter up to full and counts rules', () => {
    expect(percent(4, 8)).toBe(50);
    expect(percent(11, 8)).toBe(100);
    expect(percent(3, 0)).toBe(0);
    expect(rulesText(i18n, 0)).toBe('');
    expect(rulesText(i18n, 1)).toBe('epochs.catalog.rules(1)');
    expect(rulesText(i18n, 2)).toBe('epochs.catalog.rules.many(2)');
  });
});

describe('cancel (slice 2D.3)', () => {
  const minOnly = (enrolled: number) =>
    Offering.fromPartial({ enrolled, fields: { maxParticipants: 0, minParticipants: 6 } });

  it('measures an offering with only a minimum against it and offers to cancel it while it is under-filled', () => {
    expect(placesState(minOnly(3))).toMatchObject({ key: 'epochs.catalog.hint.low', count: 3, max: 6 });
    expect(underFilled(minOnly(3))).toBe(true);
    expect(placesState(minOnly(6))).toMatchObject({ key: 'epochs.enrol.state.enough', count: 6, max: 6 });
    expect(underFilled(minOnly(6))).toBe(false);
    expect(underFilled(limited({ requested: 11 }))).toBe(false);
  });

  it('lists the consequences of a cancel', () => {
    expect(cancelConsequences(i18n, 3, 'Di 13:30–14:30', 'Ruth Ammann')).toEqual([
      'epochs.cancel.enrolments(3)',
      'epochs.cancel.window(Di 13:30–14:30)',
      'epochs.cancel.told(Ruth Ammann)',
      'epochs.cancel.visible',
    ]);
    expect(cancelConsequences(i18n, 1, 'x', 'y')[0]).toBe('epochs.cancel.enrolments.one');
    expect(cancelConsequences(i18n, 0, 'x', 'Ruth Ammann')).toEqual([
      'epochs.cancel.toldTeachers(Ruth Ammann)',
      'epochs.cancel.visible',
    ]);
  });
});
