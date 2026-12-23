import { ListFreeStudentsResponse } from '../../../../gen/schulkern/epochs/v1/timetable';
import { ALL_FREE, coachesOf, freeByWindow } from './free';

describe('who is free in a time window', () => {
  const answer = ListFreeStudentsResponse.fromPartial({
    students: [
      { name: 'Nora Keller', coachUserId: 'm', coachName: 'Lukas Meier', siteId: 's1', levelId: 'l1' },
      { name: 'Leo Frei', coachUserId: 'a', coachName: 'Ruth Ammann', siteId: 's1', levelId: 'l2' },
      { name: 'Mia Graf', siteId: 's2', levelId: 'l1' },
    ],
    windows: [
      {
        weekday: 2,
        position: 4,
        free: [{ student: 0, hints: [{ title: 'Robotik' }] }, { student: 1 }, { student: 2 }],
      },
      { weekday: 2, position: 5, free: [] },
    ],
  });
  const names = (filter = ALL_FREE) => (freeByWindow(answer, filter).get('2.4') ?? []).map((p) => p.student.name);

  it('narrows the names, and with them the count, by site, level and coach', () => {
    expect(names()).toEqual(['Nora Keller', 'Leo Frei', 'Mia Graf']);
    expect(names({ ...ALL_FREE, site: 's1' })).toEqual(['Nora Keller', 'Leo Frei']);
    expect(names({ ...ALL_FREE, level: 'l1' })).toEqual(['Nora Keller', 'Mia Graf']);
    expect(names({ ...ALL_FREE, coach: 'a' })).toEqual(['Leo Frei']);
    expect(freeByWindow(answer, ALL_FREE).get('2.5')).toEqual([]);
    expect(freeByWindow(answer, ALL_FREE).get('2.4')![0]!.hints[0]!.title).toBe('Robotik');
  });

  it('offers every coach by name', () => {
    expect(coachesOf(answer).map((c) => c.name)).toEqual(['Lukas Meier', 'Ruth Ammann']);
  });
});
