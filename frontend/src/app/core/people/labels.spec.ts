import { GRADES, gradeInCount, gradeLabel, gradeNames, gradePick, gradeText } from './labels';
import { setOwnGradeLabels } from '../school';

// What the screens call a grade (slice 1D.16, REQ-CUST-GOV-028): the school's own label wins over the built-in one.
const i18n = {
  t: (key: string, params?: Readonly<Record<string, string | number>>) =>
    key === 'people.grade.own'
      ? String(params?.['label'])
      : key === 'people.grade.kg'
        ? 'Kindergarten'
        : `${key}:${params?.['n'] ?? ''}`,
};

describe('the grade labels', () => {
  afterEach(() => setOwnGradeLabels([]));

  it('lists all 13 grades for every picker', () => {
    expect(GRADES).toEqual([0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12]);
  });

  it('shows the own label instead of the built-in one, and the number with it in a picker', () => {
    expect(gradeText(9).key).toBe('people.grade.os');
    setOwnGradeLabels([{ grade: 9, label: '7. Klasse' }]);
    expect(gradeText(9)).toEqual({ key: 'people.grade.own', params: { label: '7. Klasse' } });
    expect(gradeLabel(i18n, 9)).toBe('7. Klasse');
    expect(gradePick(i18n, 9)).toBe('9 · 7. Klasse');
    expect(gradeText(-1).key).toBe('people.grade.noGrade');
  });

  it('says the number of HarmoS on the page of a child, once and only in the compulsory years', () => {
    expect(gradeInCount(i18n, 5)).toBe('people.grade.primary:3, 5H');
    expect(gradeInCount(i18n, 11)).toBe('people.grade.os:9, 11H');
    expect(gradeInCount(i18n, 0)).toBe('people.grade.playgroup:');
    expect(gradeInCount(i18n, 12)).toBe('people.grade.tenth:');
    expect(gradeInCount(i18n, -1)).toBe('people.grade.noGrade:');
    setOwnGradeLabels([{ grade: 5, label: '5H Mittelstufe' }]);
    expect(gradeInCount(i18n, 5)).toBe('5H Mittelstufe');
  });

  it('names a grade of the import report, which keeps the number, with the school label (ADR-24)', () => {
    setOwnGradeLabels([{ grade: 10, label: '8. Klasse' }]);
    expect(gradePick(i18n, Number('10'))).toBe('10 · 8. Klasse');
    expect(gradePick(i18n, Number('3'))).toBe('3 · people.grade.primary:1');
  });

  it('names the number in a list only where two shown grades share a label', () => {
    expect(gradeNames(i18n, [1, 2])).toEqual(['1 · Kindergarten', '2 · Kindergarten']);
    expect(gradeNames(i18n, [2, 3])).toEqual(['Kindergarten', 'people.grade.primary:1']);
    expect(gradeNames(i18n, [2, 2])).toEqual(['Kindergarten']);
  });
});
