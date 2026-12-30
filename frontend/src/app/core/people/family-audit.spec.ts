import { linkExtras } from './family-audit';

const i18n = {
  t: (key: string, params?: object) => key.replace('people.trail.', '') + (params ? JSON.stringify(params) : ''),
};

// UJ-10.S3, S52
describe('the changes in a family in the audit trail', () => {
  it('writes the days of a link and the notices', () => {
    expect(linkExtras(i18n, 'custody,informed,from=2027-03-01,until=2027-07-31')).toEqual([
      'link.informed',
      'link.from{"day":"01.03.2027"}',
      'link.until{"day":"31.07.2027"}',
    ]);
    expect(linkExtras(i18n, 'custody,pickup')).toEqual([]);
  });
});
