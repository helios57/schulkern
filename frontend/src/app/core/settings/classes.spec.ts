import { classRefusal } from './classes';

// What the server says when a class is saved or archived (slice 1D.17, UJ-17.E47, E49, E53).
describe('the refusals of a class', () => {
  it('reads each reason of the server', () => {
    expect(classRefusal('class_name_empty')).toEqual({ kind: 'empty' });
    expect(classRefusal('class_name_long')).toEqual({ kind: 'long' });
    expect(classRefusal('class_name_taken')).toEqual({ kind: 'taken' });
    expect(classRefusal('class_name_taken:Oberstufe 2')).toEqual({ kind: 'import', name: 'Oberstufe 2' });
    expect(classRefusal('no_coach:Mila Gerster|Leo Keller')).toEqual({
      kind: 'noCoach',
      names: ['Mila Gerster', 'Leo Keller'],
    });
    expect(classRefusal('no_coach:')).toEqual({ kind: 'noCoach', names: [] });
    expect(classRefusal('class_in_use:14')).toEqual({ kind: 'inUse', students: 14 });
    expect(classRefusal('internal')).toEqual({ kind: 'other' });
  });
});
