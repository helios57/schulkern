import { TimeGrid } from '../../../../gen/schulkern/core/v1/settings';
import { Offering } from '../../../../gen/schulkern/epochs/v1/offerings';
import { startGrid, unusedGrid } from './start-grid';

const grid = (id: string, classes: string[], isDefault = false) => TimeGrid.fromPartial({ id, classes, isDefault });
const offered = (moduleId: string, gridId: string) => Offering.fromPartial({ moduleId, fields: { gridId } });

describe('the grid a new offering starts with (UJ-14.S40)', () => {
  const grids = [grid('def', [], true), grid('a', ['1']), grid('b', ['2', '3'])];

  it('is the one used last for the module, before anything else', () => {
    const mine = [offered('m', 'a'), offered('m', 'def'), offered('other', 'b')];
    expect(startGrid(grids, mine, 'm', 'b')).toBe('def');
    expect(startGrid(grids, [...mine, offered('m', 'removed')], 'm', 'b')).toBe('def');
  });

  it('is else the one of her students, else one a class uses, else the default grid', () => {
    expect(startGrid(grids, [offered('other', 'def')], 'm', 'a')).toBe('a');
    expect(startGrid(grids, [], 'm', '')).toBe('b');
    expect(startGrid(grids, [], '', 'removed')).toBe('b');
    expect(startGrid([grid('def', ['4'], true), grid('b', ['2', '3'])], [], 'm', '')).toBe('def');
    expect(startGrid([grid('a', []), grid('def', [], true)], [], 'm', '')).toBe('def');
    expect(startGrid([], [], 'm', '')).toBe('');
  });

  it('warns of a grid no class uses, only when the classes are known', () => {
    expect(unusedGrid(grids, 'def')).toBe(true);
    expect(unusedGrid(grids, 'a')).toBe(false);
    expect(unusedGrid([grid('def', [], true), grid('a', [])], 'def')).toBe(false);
  });
});
