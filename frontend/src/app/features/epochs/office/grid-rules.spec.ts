import { GridGradeRule } from '../../../../gen/schulkern/epochs/v1/catalog';
import { freeGrade, hasDuplicate, isDirty, rowsOf, storedFor, toSave, withAdded } from './grid-rules';

const rule = (grade: number, siteId = ''): GridGradeRule => ({
  grade,
  siteId,
  siteName: '',
  studentCount: 4,
  students: [],
});

describe('the grades that also see a grid (slice 2D.17)', () => {
  it('adds a line for the grid site with the first free grade', () => {
    const rows = withAdded(rowsOf([rule(0, 's1'), rule(1, 's1')]), 's1');
    expect(rows).toHaveLength(3);
    expect(rows[2]).toMatchObject({ grade: 2, siteId: 's1', added: true });
    expect(freeGrade(rows, 's2')).toBe(0);
  });

  it('knows a duplicate and a change', () => {
    const saved = [rule(6, 's1')];
    const rows = rowsOf(saved);
    expect(isDirty(rows, saved)).toBe(false);
    const more = withAdded(rows, 's1');
    expect(isDirty(more, saved)).toBe(true);
    expect(hasDuplicate(more)).toBe(false);
    expect(hasDuplicate([...rows, { ...rows[0]!, key: 99 }])).toBe(true);
    expect(toSave(rows)).toEqual([{ grade: 6, siteId: 's1', siteName: '', studentCount: 0, students: [] }]);
    expect(storedFor(rows[0]!, saved)?.studentCount).toBe(4);
    expect(storedFor(more[1]!, [])).toBeUndefined();
  });
});
