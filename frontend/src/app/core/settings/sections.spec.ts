import { SchoolSettings } from '../../../gen/schulkern/core/v1/settings';
import { forNow, partOf, untouched } from './sections';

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

  it('compares the languages the school offers and the default one, nothing else', () => {
    const languages = { offered: ['de-CH', 'fr-CH'], defaultLanguage: 'de-CH' };
    const opened = at(4n, { languages });
    expect(untouched(opened, at(5n, { languages: { ...languages }, levels }), 'languages')).toBe(true);
    const other = { ...languages, defaultLanguage: 'fr-CH' };
    expect(untouched(opened, at(5n, { languages: other }), 'languages')).toBe(false);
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

  it('compares for the sites only the rooms this admin moves and that are still there', () => {
    const room = (id: string, siteId: string) => ({ id, name: id, siteId, inUse: false, uses: 0 });
    const sites = [{ id: 'a', name: 'Lernwil', inUse: true }];
    const opened = at(4n, { sites, rooms: [room('r1', 'a'), room('r2', 'a')] });
    const moves = (...ids: string[]) => ({
      $case: 'sites' as const,
      sites: { sites, classes: [], rooms: ids.map((id) => ({ id, siteId: 'b', fromSiteId: 'a' })), travel: [] },
    });
    // Another admin added a room and moved one this admin leaves alone.
    const more = at(5n, { sites, rooms: [room('r1', 'a'), room('r2', 'b'), room('r3', 'a')] });
    expect(untouched(opened, more, partOf(moves('r1'), more))).toBe(true);
    expect(untouched(opened, more, partOf(moves('r1', 'r2'), more))).toBe(false);
    // The room she moves is gone: the rest is saved, without that move.
    const less = at(5n, { sites, rooms: [room('r2', 'a')] });
    expect(untouched(opened, less, partOf(moves('r1', 'r2'), less))).toBe(true);
    expect(forNow(moves('r1', 'r2'), less).sites.rooms.map((r) => r.id)).toEqual(['r2']);
    // A renamed site is a real collision.
    const renamed = at(5n, { sites: [{ ...sites[0]!, name: 'Dorf' }], rooms: opened.rooms });
    expect(untouched(opened, renamed, partOf(moves('r1'), renamed))).toBe(false);
  });
});
