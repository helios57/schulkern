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
