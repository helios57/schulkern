import { matching } from './person-calendars';

const person = (name: string) => ({
  personId: name,
  name,
  className: '',
  grade: 0,
  active: false,
  since: undefined,
});

describe('the search of the calendars', () => {
  const people = ['Tim Aebi', 'Leo Keller', 'Nora Keller', 'Léa Köhli'].map(person);

  it('finds every word of the search, in any order and case', () => {
    expect(matching(people, '').length).toBe(4);
    expect(matching(people, 'KELLER').map((p) => p.name)).toEqual(['Leo Keller', 'Nora Keller']);
    expect(matching(people, ' keller  le ').map((p) => p.name)).toEqual(['Leo Keller', 'Nora Keller']);
    expect(matching(people, 'keller leo').map((p) => p.name)).toEqual(['Leo Keller']);
    expect(matching(people, 'kö').map((p) => p.name)).toEqual(['Léa Köhli']);
    expect(matching(people, 'meier')).toEqual([]);
  });
});
