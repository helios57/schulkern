import { initialsOf } from './school-logo';

describe('the initials of a school without a logo', () => {
  it('takes the first letters of the first two words, as the printouts do', () => {
    expect(initialsOf('Spiel-Schule')).toBe('S');
    expect(initialsOf('schule am See')).toBe('SA');
    expect(initialsOf('')).toBe('');
  });
});
