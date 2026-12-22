import { SchoolSettings } from '../../../gen/schulkern/core/v1/settings';
import { untouched } from './sections';

const at = (version: bigint, patch: Partial<SchoolSettings> = {}) => SchoolSettings.fromPartial({ version, ...patch });
const levels = [{ id: 'a', name: 'Primarschule', gradeFrom: 3, gradeTo: 8 }];

// Issue 359: all cards share one version, so a save compares what it replaces.
describe('what a save of the settings replaces', () => {
  it('is untouched while only another card changed', () => {
    const opened = at(4n, { levels, rooms: [{ id: 'r', name: 'Werkraum', siteId: '', inUse: false, uses: 0 }] });
    const now = at(5n, { levels, rooms: [{ id: 'r', name: 'Atelier', siteId: '', inUse: true, uses: 2 }] });
    expect(untouched(opened, now, 'levels')).toBe(true);
    expect(untouched(opened, now, 'rooms')).toBe(false);
    expect(untouched(opened, now, 'school')).toBe(true);
  });

  it('is changed when somebody renamed a level or a grade meanwhile', () => {
    const opened = at(4n, { levels });
    expect(untouched(opened, at(5n, { levels: [{ ...levels[0]!, name: 'Unterstufe' }] }), 'levels')).toBe(false);
    expect(untouched(opened, at(5n, { levels, gradeLabels: [{ grade: 9, label: '7. Klasse' }] }), 'levels')).toBe(
      false,
    );
  });

  it('ignores how often a room or a window is used, and the windows of another grid', () => {
    const window = { id: 'w', weekday: 1, startsAt: '08:00', endsAt: '09:00', gridId: 'g' };
    const opened = SchoolSettings.fromPartial({ timeGrids: [{ id: 'g' }], timeWindows: [window] });
    const used = SchoolSettings.fromPartial({
      timeGrids: [{ id: 'g' }],
      timeWindows: [
        { ...window, uses: 3, inUse: true },
        { ...window, id: 'x', gridId: 'h' },
      ],
    });
    expect(untouched(opened, used, { windowsOf: 'g' })).toBe(true);
    expect(untouched(opened, used, { windowsOf: 'h' })).toBe(false);
  });
});
