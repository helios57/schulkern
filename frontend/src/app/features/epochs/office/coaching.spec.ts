import { TimeWindow, TimeWindowKind } from '../../../../gen/schulkern/core/v1/settings';
import { CoachingSettings } from '../../../../gen/schulkern/epochs/v1/catalog';
import { draftOf, isDirty, ownValid, parseMax, switched, toSettings, windowRows, windowsKey } from './coaching';

const stored = (extra: Partial<CoachingSettings> = {}): CoachingSettings => ({
  gridId: 'g1',
  enabled: true,
  windowIds: ['w2', 'w1'],
  maxPerWeek: 2,
  notifyGuardians: false,
  ownWindows: [],
  colour: 0,
  ...extra,
});

const window = (id: string, weekday: number, position: number, kind: TimeWindowKind, label = ''): TimeWindow => ({
  id,
  weekday,
  position,
  startsAt: '11:00',
  endsAt: '12:00',
  kind,
  label,
  inUse: false,
  uses: 0,
  enrolments: 0,
  openUses: 0,
  gridId: 'g1',
});

describe('the coaching settings of a grid (slice 2F.9c)', () => {
  it('starts as off with the guardians told for a grid without settings', () => {
    expect(draftOf(undefined)).toEqual({
      enabled: false,
      windowIds: new Set(),
      max: '',
      notify: true,
      own: [],
      colour: 0,
    });
    expect(draftOf(stored())).toEqual({
      enabled: true,
      windowIds: new Set(['w1', 'w2']),
      max: '2',
      notify: false,
      own: [],
      colour: 0,
    });
    expect(draftOf(stored({ maxPerWeek: 0 })).max).toBe('');
  });

  it('takes 1 to 10 or empty as the maximum', () => {
    expect(parseMax('')).toBe(0);
    expect(parseMax(' 3 ')).toBe(3);
    expect(parseMax('10')).toBe(10);
    for (const bad of ['0', '11', '-1', '2.5', 'x', '100']) expect(parseMax(bad)).toBeNull();
  });

  it('sends the sorted marks and the maximum, nothing for a bad maximum', () => {
    expect(toSettings('g1', draftOf(stored()))).toEqual({ ...stored(), windowIds: ['w1', 'w2'] });
    expect(toSettings('g1', { ...draftOf(stored()), max: '0' })).toBeNull();
    expect(toSettings('g1', { ...draftOf(stored()), max: '' })?.maxPerWeek).toBe(0);
  });

  it('gives a bad maximum up when it is switched off, for the field is hidden then, and keeps a good one', () => {
    const saved = draftOf(stored());
    const off = switched({ ...saved, max: '0' }, false, saved);
    expect(off).toEqual({ ...saved, enabled: false, max: '2' });
    expect(toSettings('g1', off)?.enabled).toBe(false);
    expect(switched({ ...saved, max: '3' }, false, saved).max).toBe('3');
    expect(switched({ ...saved, enabled: false, max: '0' }, true, saved).max).toBe('0');
  });

  it('takes a window of its own with a time from–to, each once, and gives a bad one up when it is switched off', () => {
    const noon = { weekday: 2, startsAt: '12:15', endsAt: '12:45' };
    const saved = draftOf(stored());
    expect(ownValid([noon, { ...noon, weekday: 4 }])).toBe(true);
    for (const bad of [[{ ...noon, endsAt: '' }], [{ ...noon, startsAt: '13:00' }], [noon, noon]]) {
      expect(ownValid(bad)).toBe(false);
      expect(toSettings('g1', { ...saved, own: bad })).toBeNull();
      expect(switched({ ...saved, own: bad }, false, saved).own).toEqual([]);
    }
    const two = { ...saved, own: [{ ...noon, weekday: 4 }, noon], colour: 5 };
    expect(toSettings('g1', two)).toMatchObject({ ownWindows: [noon, { ...noon, weekday: 4 }], colour: 5 });
    expect(isDirty(two, { ...two, own: [noon, { ...noon, weekday: 4 }] })).toBe(false);
    expect(isDirty(two, saved)).toBe(true);
    expect(isDirty({ ...saved, colour: 5 }, saved)).toBe(true);
  });

  it('says one window in the singular', () => {
    expect(windowsKey(1)).toBe('epochs.coaching.windowsOne');
    expect(windowsKey(2)).toBe('epochs.coaching.windowsN');
  });

  it('knows a change of each field', () => {
    const saved = draftOf(stored());
    expect(isDirty(saved, saved)).toBe(false);
    expect(isDirty({ ...saved, enabled: false }, saved)).toBe(true);
    expect(isDirty({ ...saved, notify: true }, saved)).toBe(true);
    expect(isDirty({ ...saved, max: '3' }, saved)).toBe(true);
    expect(isDirty({ ...saved, windowIds: new Set(['w1']) }, saved)).toBe(true);
    expect(isDirty({ ...saved, windowIds: new Set(['w1', 'w3']) }, saved)).toBe(true);
  });

  it('numbers the windows that take offerings per day and gives a fixed block no number or choice', () => {
    const rows = windowRows([
      window('b', 2, 2, TimeWindowKind.TIME_WINDOW_KIND_MODULE),
      window('c', 3, 1, TimeWindowKind.TIME_WINDOW_KIND_FIXED, 'Coaching'),
      window('a', 2, 1, TimeWindowKind.TIME_WINDOW_KIND_MODULE),
      window('', 2, 3, TimeWindowKind.TIME_WINDOW_KIND_MODULE),
      window('d', 3, 2, TimeWindowKind.TIME_WINDOW_KIND_MODULE),
    ]);
    expect(rows.map((r) => [r.id, r.weekday, r.n])).toEqual([
      ['a', 2, 1],
      ['b', 2, 2],
      ['c', 3, null],
      ['d', 3, 1],
    ]);
  });
});
