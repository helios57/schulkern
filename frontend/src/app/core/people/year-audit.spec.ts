import { yearChange } from './year-audit';

const i18n = {
  t: (key: string, params?: object) => `${key.split('.').slice(2).join('.')}${params ? JSON.stringify(params) : ''}`,
};
const of = (action: string, before: string, after: string, field = '') =>
  yearChange(i18n as never, { action, before, after, field });

describe('the audit trail of a school year in preparation', () => {
  it('names what stood by hand for a child and what stands now', () => {
    expect(of('YEAR_STUDENT_SET', '', 'goes:true')).toBe('year.proposal → year.goes');
    expect(of('YEAR_STUDENT_SET', 'class:|coach:Petra: Lang', 'goes:false|level:Primarschule')).toBe(
      'year.class{"value":"year.open"}, year.coach{"value":"Petra: Lang"} → year.stays, year.level{"value":"Primarschule"}',
    );
    expect(of('YEAR_STUDENT_SET', '', 'grade:5')).toContain('year.grade');
    expect(of('YEAR_STUDENT_SET', '', 'later:x')).toBe('year.proposal → later:x');
  });

  it('names groups, classes, a reset and a year that was removed', () => {
    expect(of('YEAR_GROUP_MOVED', 'OS 7/8|11|OS 8/9', 'OS 7/8|11|')).toMatch(
      /^OS 7\/8, .*: OS 8\/9 → OS 7\/8, .*: year\.open$/,
    );
    expect(of('YEAR_CLASS_SET', '', 'OS 9||Simon Hunziker|12')).toBe(
      'year.none → OS 9, Simon Hunziker, year.places{"value":"12"}',
    );
    expect(of('YEAR_RESET', '8|2|1', '')).toBe('year.reset{"choices":"8","moves":"2","classes":"1"}');
    expect(of('YEAR_RESET', '2027/28', '', 'year_removed')).toBe('year.removed{"value":"2027/28"}');
    expect(of('MEAL_PRICE_SET', 'a', 'b')).toBeUndefined();
  });
});
