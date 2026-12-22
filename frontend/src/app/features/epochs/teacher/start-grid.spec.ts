import { TimeGrid } from '../../../../gen/schulkern/core/v1/settings';
import { Offering } from '../../../../gen/schulkern/epochs/v1/offerings';
import { Start, startGrid, unusedGrid } from './start-grid';

const grid = (id: string, classes: string[], isDefault = false) => TimeGrid.fromPartial({ id, classes, isDefault });
const offered = (moduleId: string, gridId: string) => Offering.fromPartial({ moduleId, fields: { gridId } });

const mine = (offerings: Offering[], studentsGridId = '', teachers: Start['teachers'] = []): Start => ({
  offerings,
  studentsGridId,
  teachers,
});

describe('the grid a new offering starts with (UJ-14.S40)', () => {
  const grids = [grid('def', [], true), grid('a', ['1']), grid('b', ['2', '3'])];

  it('is the one used last for the module, before anything else', () => {
    const own = [offered('m', 'a'), offered('m', 'def'), offered('other', 'b')];
    expect(startGrid(grids, mine(own, 'b'), 'm')).toBe('def');
    expect(startGrid(grids, mine([...own, offered('m', 'removed')], 'b'), 'm')).toBe('def');
  });

  it('is else the one of her students, else one a class uses, else the default grid', () => {
    expect(startGrid(grids, mine([offered('other', 'def')], 'a'), 'm')).toBe('a');
    expect(startGrid(grids, mine([]), 'm')).toBe('b');
    expect(startGrid(grids, mine([], 'removed'), '')).toBe('b');
    expect(startGrid([grid('def', ['4'], true), grid('b', ['2', '3'])], mine([]), 'm')).toBe('def');
    expect(startGrid([grid('a', []), grid('def', [], true)], mine([]), 'm')).toBe('def');
    expect(startGrid([], mine([]), 'm')).toBe('');
  });

  it('follows the teacher the school admin offers for, never her own offerings and students', () => {
    const teacher = { userId: 't', name: 'T', studentsGridId: 'a', lastGrids: [{ moduleId: 'm', gridId: 'def' }] };
    const admin = mine([offered('m', 'b'), offered('x', 'b')], 'b', [teacher]);
    expect(startGrid(grids, admin, 'm', 't')).toBe('def');
    expect(startGrid(grids, admin, 'x', 't')).toBe('a');
    expect(startGrid(grids, admin, 'x')).toBe('b');
  });

  it('prefers a grid that has the Art of the module, but never one no class uses', () => {
    const own = mine([offered('m', 'a')], 'a');
    expect(startGrid(grids, own, 'm', '', new Set(['b']))).toBe('b');
    expect(startGrid(grids, own, 'm', '', new Set(['a', 'b']))).toBe('a');
    expect(startGrid(grids, own, 'm', '', new Set(['def']))).toBe('a');
  });

  it('warns of a grid no class uses, only when the classes are known', () => {
    expect(unusedGrid(grids, 'def')).toBe(true);
    expect(unusedGrid(grids, 'a')).toBe(false);
    expect(unusedGrid([grid('def', [], true), grid('a', [])], 'def')).toBe(false);
  });
});
