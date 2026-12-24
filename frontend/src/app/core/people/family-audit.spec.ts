import { familyChange, linkExtras } from './family-audit';

const i18n = {
  t: (key: string, params?: object) => key.replace('people.trail.', '') + (params ? JSON.stringify(params) : ''),
};
const entry = (action: string, before: string, after: string, relatedName = '') => ({
  action,
  before,
  after,
  relatedName,
  subjectName: 'Mael Wyss',
});

// UJ-10.S3, S50, S52
describe('the changes in a family in the audit trail', () => {
  it('writes the days of a link and the notices', () => {
    expect(linkExtras(i18n, 'custody,informed,from=2027-03-01,until=2027-07-31')).toEqual([
      'link.informed',
      'link.from{"day":"01.03.2027"}',
      'link.until{"day":"31.07.2027"}',
    ]);
    expect(linkExtras(i18n, 'custody,pickup')).toEqual([]);
  });

  it('names who a restriction is about: by the account, or as it was written', () => {
    const open = 'KESB 2027-014 · 2027-01-11|';
    expect(familyChange(i18n, entry('PICKUP_RESTRICTION_RECORDED', '', open, 'Reto Wyss'))).toBe(
      'change.restrictionRecorded{"person":"Reto Wyss","after":"KESB 2027-014, link.from{\\"day\\":\\"11.01.2027\\"}"}',
    );
    const other = 'KESB 2027-020 · 2027-01-11|2027-07-31 · Peter Muster';
    expect(familyChange(i18n, entry('PICKUP_RESTRICTION_ENDED', other, ''))).toBe(
      'change.restrictionEnded{"person":"Peter Muster","before":"KESB 2027-020, link.from{\\"day\\":\\"11.01.2027\\"} link.until{\\"day\\":\\"31.07.2027\\"}"}',
    );
    expect(familyChange(i18n, entry('PICKUP_RESTRICTION_CHANGED', 'alt', other))).toContain('"before":"alt"');
    expect(familyChange(i18n, entry('PICKUP_RESTRICTION_ENDED', open, ''))).toContain('people.audit.gone');
  });

  it('names the child whose contract finance checked, and leaves every other entry alone', () => {
    expect(familyChange(i18n, entry('FAMILY_CHECK_DONE', '2027-01-11', '', 'Mael Wyss'))).toBe(
      'change.familyCheckDone{"child":"Mael Wyss","day":"11.01.2027"}',
    );
    expect(familyChange(i18n, entry('ROLES_CHANGED', '', ''))).toBeUndefined();
  });
});
