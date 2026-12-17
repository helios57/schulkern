import { TimeWindow, TimeWindowKind } from '../../../gen/schulkern/core/v1/settings';
import { fold, nameErrors, proposePrefix, rowNamed, subjectErrors, validPrefix } from './lists';
import {
  GridDraft,
  WindowDraft,
  appended,
  changedWindows,
  copied,
  dayRange,
  draftOf,
  defaultGridId,
  gridRefusal,
  gridSummary,
  invalidDays,
  minutesOf,
  numbers,
  problems,
  signature,
  timeOf,
  total,
  windowsOf,
} from './time-windows';

const tw = (weekday: number, position: number, startsAt: string, endsAt: string, label = ''): TimeWindow => ({
  id: `${weekday}-${position}`,
  weekday,
  position,
  startsAt,
  endsAt,
  kind: label ? TimeWindowKind.TIME_WINDOW_KIND_FIXED : TimeWindowKind.TIME_WINDOW_KIND_MODULE,
  label,
  inUse: false,
  uses: 0,
  openUses: 0,
  enrolments: 0,
  gridId: '',
});

const row = (start: string, end: string, extra: Partial<WindowDraft> = {}): WindowDraft => ({
  key: 0,
  id: '',
  start,
  end,
  fixed: false,
  label: '',
  inUse: false,
  ...extra,
});

describe('the time windows', () => {
  const saved = [
    tw(1, 1, '08:30', '09:30'),
    tw(1, 2, '09:45', '10:45'),
    tw(3, 2, '10:00', '11:00'),
    tw(3, 1, '08:45', '09:45'),
    tw(3, 3, '11:00', '11:45', 'Coaching'),
    tw(5, 1, '08:45', '09:45'),
    tw(5, 2, '10:00', '11:00'),
    tw(5, 3, '11:00', '11:45', 'Coaching'),
  ];

  it('reads the saved grid per day by position and writes it back unchanged', () => {
    const grid = draftOf(saved);
    expect(grid[3]!.map((w) => w.start)).toEqual(['08:45', '10:00', '11:00']);
    expect(grid[3]![2]!.fixed).toBe(true);
    expect(grid[2]).toEqual([]);
    expect(total(grid)).toBe(8);
    const back = windowsOf(grid);
    expect(back.find((w) => w.label === 'Coaching' && w.weekday === 5)?.kind).toBe(
      TimeWindowKind.TIME_WINDOW_KIND_FIXED,
    );
    expect(signature(draftOf(back.map((w, i) => ({ ...w, position: i + 1 }))))).toBe(signature(grid));
  });

  it('numbers the module windows and leaves a fixed block without a number', () => {
    expect(numbers(draftOf(saved)[3]!)).toEqual([1, 2, null]);
  });

  it('finds an end before the start, a missing label and overlaps, and names the days to correct', () => {
    const day = [
      row('08:30', '09:30'),
      row('09:00', '10:00'),
      row('10:00', '09:00'),
      row('11:00', '11:30', { fixed: true }),
    ];
    expect(problems(day)).toEqual([
      { kind: 'overlapWindow', n: 2 },
      { kind: 'overlapWindow', n: 1 },
      { kind: 'order' },
      { kind: 'label' },
    ]);
    const block = [row('08:00', '09:00'), row('08:30', '09:30', { fixed: true, label: 'Coaching' })];
    expect(problems(block)[0]).toEqual({ kind: 'overlapBlock', label: 'Coaching' });
    // Windows that touch are fine.
    expect(problems([row('10:00', '11:00'), row('11:00', '11:45')])).toEqual([null, null]);
    const grid: GridDraft = { 1: [row('10:00', '09:00')], 2: day, 3: [row('08:00', '09:00')] };
    expect(invalidDays(grid)).toEqual([1, 2]);
  });

  it('adds a window after the last one and copies a day onto others, keeping the saved IDs by place', () => {
    const mon = [row('08:30', '09:30', { id: 'a' }), row('09:45', '10:45', { id: 'b' })];
    expect(appended(mon, false)).toMatchObject({ start: '11:00', end: '12:00', id: '', fixed: false });
    expect(appended([], true)).toMatchObject({ start: '08:30', end: '09:30', fixed: true });
    const grid: GridDraft = {
      1: [...mon, row('11:00', '12:00')],
      2: [row('07:00', '08:00', { id: 'x' })],
      4: [
        row('07:00', '08:00', { id: 'y' }),
        row('09:00', '10:00', { id: 'z' }),
        row('15:00', '16:00', { id: 'used', inUse: true }),
        row('17:00', '18:00', { id: 'gone' }),
      ],
    };
    const after = copied(grid, 1, [1, 2, 4]);
    expect(after[2]!.map((w) => [w.id, w.start])).toEqual([
      ['x', '08:30'],
      ['', '09:45'],
      ['', '11:00'],
    ]);
    // A target's saved window keeps its ID by place (an in-use one then has new times, which Phase 2
    // warns about); a further one goes unless it is in use.
    expect(after[4]!.map((w) => [w.id, w.start])).toEqual([
      ['y', '08:30'],
      ['z', '09:45'],
      ['used', '11:00'],
    ]);
    const kept = copied(
      { 1: mon, 4: [row('07:00', '08:00'), row('09:00', '10:00'), row('15:00', '16:00', { id: 'u', inUse: true })] },
      1,
      [4],
    );
    expect(kept[4]!.map((w) => w.id)).toEqual(['', '', 'u']);
    expect(after[1]).toBe(grid[1]);
  });

  it('reads and writes times, and the first and last time of a day', () => {
    expect(minutesOf('08:30')).toBe(510);
    expect(minutesOf('24:00')).toBeNull();
    expect(minutesOf('8:30')).toBeNull();
    expect(timeOf(510)).toBe('08:30');
    expect(timeOf(24 * 60 + 10)).toBe('23:59');
    expect(dayRange([row('09:45', '10:45'), row('08:30', '09:30'), row('11:00', '10:00')])).toEqual({
      first: '08:30',
      last: '10:45',
    });
    expect(dayRange([])).toBeNull();
  });

  it('sums the grid up, days with the same windows together', () => {
    const line = gridSummary(
      [...saved, tw(2, 1, '08:30', '09:30'), tw(2, 2, '09:45', '10:45')],
      (d) => ['', 'Mo', 'Di', 'Mi', 'Do', 'Fr'][d]!,
      (n, blocks) => (blocks.length ? `${n} und ${blocks.join(', ')}` : String(n)),
    );
    expect(line).toBe('Mo, Di: 2 · Mi, Fr: 2 und Coaching');
  });
});

describe('the lists of the settings', () => {
  const r = (key: number, name: string, id = '') => ({ key, id, name, inUse: false });

  it('finds a missing name once saving was tried and a name an earlier row has', () => {
    const rows = [r(1, 'Atelier'), r(2, ' atelier '), r(3, ''), r(4, 'x'.repeat(61))];
    expect(nameErrors(rows, false, 'settings.rooms.duplicate')).toEqual({
      2: 'settings.rooms.duplicate',
      4: 'settings.list.nameLong',
    });
    expect(nameErrors(rows, true, 'settings.rooms.duplicate')[3]).toBe('settings.list.nameMissing');
    expect(rowNamed(rows, 'ATELIER')?.key).toBe(2);
    expect(fold('  Zimmer   5 ')).toBe('zimmer 5');
  });

  it('proposes a prefix from the name and checks prefixes', () => {
    expect(proposePrefix('Robotik')).toBe('ROB');
    expect(proposePrefix('Ökologie')).toBe('OKO');
    expect(proposePrefix('3D')).toBe('D');
    expect(validPrefix('rob')).toBe(true);
    expect(validPrefix('RÖB')).toBe(false);
    const subjects = [
      { ...r(1, 'Mathematik', 'm'), prefix: 'MAT', touched: true },
      { ...r(2, 'Musik'), prefix: 'mat', touched: true },
      { ...r(3, 'Robotik'), prefix: 'RO', touched: true },
    ];
    expect(subjectErrors(subjects, false).prefix).toEqual({ 2: 'settings.subjects.prefixTaken' });
    expect(subjectErrors(subjects, true).prefix).toEqual({
      2: 'settings.subjects.prefixTaken',
      3: 'settings.subjects.prefixFormat',
    });
  });
});

describe('changedWindows', () => {
  const used = (w: TimeWindow, uses: number, enrolments: number): TimeWindow => ({
    ...w,
    inUse: true,
    uses,
    openUses: uses,
    enrolments,
  });
  const base = draftOf([
    used(tw(1, 1, '08:30', '09:30'), 3, 36),
    tw(1, 2, '09:45', '10:45'),
    used(tw(1, 3, '11:00', '11:45', 'Coaching'), 2, 5),
  ]);

  it('lists a window in use whose time differs, with what takes it', () => {
    const draft = { ...base, 1: base[1]!.map((w) => (w.start === '08:30' ? { ...w, start: '08:45' } : w)) };
    expect(changedWindows(base, draft)).toEqual([
      { key: draft[1]![0]!.key, day: 1, n: 1, old: '08:30–09:30', now: '08:45–09:30', uses: 3, enrolments: 36 },
    ]);
  });

  it('ignores an unused window, an unchanged one and a new row', () => {
    const draft = {
      ...base,
      1: [...base[1]!.map((w) => (w.start === '09:45' ? { ...w, start: '10:00' } : w)), appended(base[1]!, false)],
    };
    expect(changedWindows(base, draft)).toEqual([]);
  });

  it('shows an unreadable time as a question mark', () => {
    const draft = { ...base, 1: base[1]!.map((w) => (w.start === '08:30' ? { ...w, end: '' } : w)) };
    expect(changedWindows(base, draft)[0]?.now).toBe('08:30–?');
  });
});

describe('time grids', () => {
  it('reads the refusals of the server', () => {
    expect(gridRefusal('grid_overlap:Spielhausen: Mittel')).toEqual({ kind: 'overlap', name: 'Spielhausen: Mittel' });
    expect(gridRefusal('grid_duplicate:Spielhausen')).toEqual({ kind: 'duplicate', name: 'Spielhausen' });
    expect(gridRefusal('grid_scope')).toEqual({ kind: 'scope' });
    expect(gridRefusal('grid_name')).toEqual({ kind: 'name' });
    expect(gridRefusal('grid_in_use:3')).toEqual({ kind: 'inUse', n: 3 });
    expect(gridRefusal('stale')).toBeNull();
  });

  it('finds the default grid, empty without grids', () => {
    expect(defaultGridId([])).toBe('');
    expect(
      defaultGridId([
        { id: 'a', isDefault: false },
        { id: 'b', isDefault: true },
      ] as never),
    ).toBe('b');
  });

  it('sends the grid on each window', () => {
    const draft = draftOf([tw(1, 1, '08:00', '09:00')]);
    expect(windowsOf(draft, 'g1').every((w) => w.gridId === 'g1')).toBe(true);
  });
});
