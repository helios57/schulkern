import { GetTimetableResponse } from '../../../../gen/schulkern/epochs/v1/timetable';
import { cellsOf, firstDay, unplacedOf } from './timetable';

const answer = GetTimetableResponse.fromPartial({
  slots: [
    { weekday: 1, position: 1, startsAt: '08:30', endsAt: '09:30' },
    { weekday: 2, position: 1, startsAt: '08:30', endsAt: '09:30', offeringIds: ['holz', 'chor', 'gone'] },
    { weekday: 2, position: 2, startsAt: '09:45', endsAt: '10:45', fixedLabel: 'Coaching' },
    { weekday: 3, position: 0, row: 3, startsAt: '12:15', endsAt: '13:35', offeringIds: ['chor'] },
  ],
  offerings: [{ id: 'chor' }, { id: 'holz' }, { id: 'lesen' }],
  unplacedOfferingIds: ['lesen'],
});

describe('the timetable of all offerings', () => {
  it('places the offerings by weekday and window, in the order of the server', () => {
    expect(cellsOf(answer, 1).map((c) => c.offerings.length)).toEqual([0]);
    const tuesday = cellsOf(answer, 2);
    expect(tuesday.map((c) => c.offerings.map((o) => o.id))).toEqual([['holz', 'chor'], []]);
    expect(tuesday[1].slot.fixedLabel).toBe('Coaching');
    expect(cellsOf(answer, 3).map((c) => [c.slot.row, c.offerings.length])).toEqual([[3, 1]]);
  });

  it('lists those without a window apart and opens on the first day with offerings', () => {
    expect(unplacedOf(answer).map((o) => o.id)).toEqual(['lesen']);
    expect(firstDay(answer)).toBe(2);
    expect(firstDay(GetTimetableResponse.fromPartial({}))).toBe(1);
  });
});
