import {
  LevelDraft,
  checkLabels,
  checkLevels,
  harmosLabels,
  labelDrafts,
  labelRequest,
  levelInUse,
  levelRequest,
  newLevel,
} from './levels';

const level = (key: number, name: string, from: number, to: number): LevelDraft => ({ key, id: '', name, from, to });

// The levels and the own grade labels of the school settings (slice 1D.16, UJ-17.E46, E52, S77).
describe('the levels of the school', () => {
  it('accepts the defaults and a split', () => {
    expect(
      checkLevels([level(1, 'Spielgruppe', 0, 0), level(2, 'Kindergarten', 1, 2), level(3, 'Rest', 3, 12)]),
    ).toEqual({});
    expect(checkLevels([level(1, 'Unterstufe', 3, 4), level(2, 'Mittelstufe', 5, 8)])).toEqual({});
  });

  it('names the overlap at the later level, with the earlier one and the first shared grade', () => {
    const unter = level(1, 'Unterstufe', 3, 4);
    const issues = checkLevels([unter, level(2, 'Mittelstufe', 4, 8)]);
    expect(issues[2]?.range).toEqual({ kind: 'overlap', other: unter, grade: 4 });
    expect(issues[1]).toBeUndefined();
  });

  it('shows an empty name and an overlap at once, and refuses a duplicate name ignoring case', () => {
    const issues = checkLevels([level(1, 'Unterstufe', 3, 4), level(2, 'Mittelstufe', 4, 8), level(3, ' ', 9, 12)]);
    expect(issues[2]?.range?.kind).toBe('overlap');
    expect(issues[3]?.name).toBe('empty');
    expect(checkLevels([level(1, 'Stufe', 0, 1), level(2, ' stufe ', 2, 3)])[2]?.name).toBe('duplicate');
    expect(checkLevels([level(1, 'x'.repeat(41), 0, 1)])[1]?.name).toBe('long');
    expect(checkLevels([level(1, 'A', 5, 4)])[1]?.range).toEqual({ kind: 'invalid' });
  });

  it('sends the levels in the order of their grades with tidy names', () => {
    expect(levelRequest([level(2, ' Mittel  stufe ', 5, 8), level(1, 'Unter', 3, 4)])).toEqual([
      { id: '', name: 'Unter', gradeFrom: 3, gradeTo: 4 },
      { id: '', name: 'Mittel stufe', gradeFrom: 5, gradeTo: 8 },
    ]);
  });

  it('starts a new level after the last one', () => {
    expect(newLevel([level(1, 'A', 0, 4)])).toMatchObject({ id: '', name: '', from: 5, to: 5 });
    expect(newLevel([])).toMatchObject({ from: 0, to: 0 });
    expect(newLevel([level(1, 'A', 0, 12)])).toMatchObject({ from: 12, to: 12 });
  });
});

describe('the own grade labels', () => {
  const draft = (own: Record<number, string>) =>
    labelDrafts(Object.entries(own).map(([grade, label]) => ({ grade: +grade, label })));

  it('lists the 13 grades, each with an own label or the built-in one (null)', () => {
    const labels = draft({ 9: '7. Klasse' });
    expect(labels).toHaveLength(13);
    expect(labels[9]).toEqual({ grade: 9, own: '7. Klasse' });
    expect(labels[10]).toEqual({ grade: 10, own: null });
    expect(labelRequest(labels)).toEqual([{ grade: 9, label: '7. Klasse' }]);
  });

  it('refuses an empty own label and one another grade shows already, naming that grade', () => {
    expect(checkLabels(draft({ 11: '' }))[11]).toEqual({ kind: 'empty' });
    expect(checkLabels(draft({ 11: '5. Klasse' }))[11]).toEqual({ kind: 'taken', other: 7 });
    expect(checkLabels(draft({ 9: '7. Klasse', 10: '8. Klasse', 11: '9. Klasse' }))).toEqual({});
  });

  it('applies the rule to the whole list, always against the de-CH labels and ignoring case', () => {
    // OS 9 for grade 9 is fine while grade 11 shows 9. Klasse; without it, Standard on 11 clashes.
    expect(checkLabels(draft({ 9: 'OS 9', 11: '9. Klasse' }))).toEqual({});
    expect(checkLabels(draft({ 9: 'os 9' }))[11]).toEqual({ kind: 'taken', other: 9 });
    // A swap or a shift is fine in one save.
    expect(checkLabels(draft({ 7: '6. Klasse', 8: '5. Klasse' }))).toEqual({});
  });

  it('exempts the two built-in Kindergarten labels, and only while both are built-in', () => {
    expect(checkLabels(draft({}))).toEqual({});
    expect(checkLabels(draft({ 1: 'Kindergarten' }))[2]).toEqual({ kind: 'taken', other: 1 });
  });

  it('fills the grades 1 to 11 with 1H to 11H and leaves 0 and 12 (HarmoS-Bezeichnungen)', () => {
    const labels = harmosLabels(draft({ 0: 'Spielgruppe 3+', 9: '7. Klasse' }));
    expect(labels.map((l) => l.own)).toEqual([
      'Spielgruppe 3+',
      '1H',
      '2H',
      '3H',
      '4H',
      '5H',
      '6H',
      '7H',
      '8H',
      '9H',
      '10H',
      '11H',
      null,
    ]);
    expect(checkLabels(labels)).toEqual({});
  });
});

describe('levelInUse', () => {
  it('reads the level name and the number of grids', () => {
    expect(levelInUse('level_in_use:Mittelstufe:2:0')).toEqual({ name: 'Mittelstufe', grids: 2, students: 0 });
    expect(levelInUse('level_in_use:Stufe: A:1:3')).toEqual({ name: 'Stufe: A', grids: 1, students: 3 });
    expect(levelInUse('level_in_use:Oberstufe:0:1')).toEqual({ name: 'Oberstufe', grids: 0, students: 1 });
  });
  it('ignores other refusals', () => {
    expect(levelInUse('level_overlap:1:0:4')).toBeNull();
    expect(levelInUse('level_in_use:Mittelstufe')).toBeNull();
    expect(levelInUse('level_in_use:Mittelstufe:0:0')).toBeNull();
  });
});
