import { SchoolSettings } from '../../../gen/schulkern/core/v1/settings';
import { crossing } from './noon-card';

describe('the lessons over noon', () => {
  const day = (n: number) => ['', 'Mo', 'Di', 'Mi'][n]!;
  const window = (gridId: string, weekday: number, startsAt: string, endsAt: string) => ({
    gridId,
    weekday,
    startsAt,
    endsAt,
  });
  const windows = [
    window('a', 1, '10:20', '12:00'),
    window('a', 1, '12:00', '13:30'),
    window('a', 2, '11:20', '12:10'),
    window('a', 3, '11:30', '12:30'),
    window('b', 2, '11:55', '12:45'),
  ];

  it('names those that begin before it and end after it, by grid from two on', () => {
    const one = SchoolSettings.fromPartial({
      timeGrids: [{ id: 'a', name: 'Standard' }],
      timeWindows: windows.slice(0, 4),
    });
    expect(crossing(one, '12:00', day)).toEqual(['Di 11:20–12:10, Mi 11:30–12:30']);
    expect(crossing(one, '11:20', day)).toEqual(['Mo 10:20–12:00']);
    const two = SchoolSettings.fromPartial({
      timeGrids: [
        { id: 'a', name: 'Standard' },
        { id: 'b', name: 'Oberstufe' },
      ],
      timeWindows: windows,
    });
    expect(crossing(two, '12:00', day)).toEqual([
      'Standard: Di 11:20–12:10, Mi 11:30–12:30',
      'Oberstufe: Di 11:55–12:45',
    ]);
    expect(crossing(two, '', day)).toEqual([]);
  });
});
