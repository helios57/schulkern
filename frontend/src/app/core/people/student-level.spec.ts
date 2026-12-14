import { StudentLevel } from '../../../gen/schulkern/common/v1/types';
import { I18n } from '../i18n/i18n';
import { levelLine } from './student-level';

/** The key and its parameters, so a test sees which text a level gets. */
const keys = {
  t: (key: string, params?: Readonly<Record<string, string | number>>) =>
    params ? `${key}${JSON.stringify(params)}` : key,
} as unknown as I18n;

const level = (extra: Partial<StudentLevel>): StudentLevel => ({
  levelId: 'l1',
  name: 'Mittelstufe',
  byHand: false,
  yearName: '',
  gradeLevelId: 'l1',
  gradeLevelName: 'Mittelstufe',
  ...extra,
});

describe('a student level line (UJ-17.S76)', () => {
  it('says the level by grade, or by hand until the end of the school year', () => {
    expect(levelLine(keys, level({}))).toBe('people.level.byGrade{"level":"Mittelstufe"}');
    expect(levelLine(keys, level({ byHand: true, yearName: '2026/27' }))).toBe(
      'people.level.byHand{"level":"Mittelstufe","year":"2026/27"}',
    );
  });
  it('says there is none for a grade no level holds', () => {
    expect(levelLine(keys, level({ levelId: '', name: '' }))).toBe('people.level.none');
    expect(levelLine(keys, undefined)).toBe('people.level.none');
  });
});
