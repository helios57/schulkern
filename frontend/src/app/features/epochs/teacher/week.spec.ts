import { describe, expect, it } from 'vitest';
import { Offering } from '../../../../gen/schulkern/epochs/v1/offerings';
import { GridWindow } from '../../../../gen/schulkern/epochs/v1/plans';
import { peopleText, weekCells } from './week';

const window = (weekday: number, position: number, fixed = false) =>
  ({ weekday, position, startsAt: '08:00', endsAt: '09:00', fixed, label: fixed ? 'Coaching' : '' }) as GridWindow;
const offering = (weekday: number, first: number, last: number, extra: Partial<Offering['fields']> = {}) =>
  ({
    id: `${weekday}-${first}`,
    enrolled: 11,
    fields: { weekday, firstWindow: first, lastWindow: last, noFixedTime: false, ...extra },
  }) as Offering;

describe('weekCells', () => {
  const windows = [window(2, 1), window(2, 2), window(2, 3, true), window(3, 1)];

  it('shows an offering over two windows in both and leaves out the windows with nothing', () => {
    const cells = weekCells(windows, [offering(2, 1, 2)], 2);
    expect(cells.map((c) => [c.window.position, c.offerings.length])).toEqual([
      [1, 1],
      [2, 1],
      [3, 0],
    ]);
    expect(weekCells(windows, [offering(2, 1, 2)], 3)).toEqual([]);
  });

  it('ignores an offering without a fixed time', () => {
    expect(weekCells(windows, [offering(0, 0, 0, { noFixedTime: true })], 2).map((c) => c.window.position)).toEqual([
      3,
    ]);
  });
});

describe('peopleText', () => {
  it('says "n of max" only with a maximum', () => {
    const of = (n: number, max: number) => `${n} von ${max}`;
    expect(peopleText(offering(2, 1, 1, { maxParticipants: 12 }), of)).toBe('11 von 12');
    expect(peopleText(offering(2, 1, 1), of)).toBe('11');
  });
});

describe('weekCells with an own time', () => {
  const own = (start: string, end: string) =>
    ({
      id: 'own',
      enrolled: 1,
      startsAt: start,
      endsAt: end,
      fields: { weekday: 2, firstWindow: 0, lastWindow: 0, noFixedTime: false, ownStart: start, ownEnd: end },
    }) as Offering;

  it('places it in every module window its real times overlap', () => {
    const w = [
      { ...window(2, 1), startsAt: '08:00', endsAt: '09:00' },
      { ...window(2, 2), startsAt: '09:00', endsAt: '10:00' },
      { ...window(2, 3, true), startsAt: '09:30', endsAt: '10:30' },
    ];
    const cells = weekCells(w, [own('08:30', '09:30')], 2);
    expect(cells.map((c) => [c.window.position, c.offerings.length])).toEqual([
      [1, 1],
      [2, 1],
      [3, 0],
    ]);
  });

  it('lets touching ends not overlap', () => {
    const w = [
      { ...window(2, 1), startsAt: '08:00', endsAt: '09:00' },
      { ...window(2, 2), startsAt: '09:00', endsAt: '10:00' },
    ];
    expect(weekCells(w, [own('08:30', '09:00')], 2).map((c) => c.window.position)).toEqual([1]);
  });
});
