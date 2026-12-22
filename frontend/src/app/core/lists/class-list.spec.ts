import { ClassListChild } from '../../../gen/schulkern/core/v1/lists';
import { SORTED, Searched, foundChildren, levelGroups } from './class-list';

// REQ-CUST-GOV-052, UJ-17.S125, S127, E127.
describe('the class list', () => {
  const levels = [
    { id: 'k', name: 'Kindergarten' },
    { id: 'u', name: 'Unterstufe' },
  ];
  const sites = [
    { id: '1', name: 'Lernwil' },
    { id: '2', name: 'Spielhausen' },
  ];
  const child = (name: string, className: string, levelId: string, coachName: string, siteId = '2') => {
    const [firstName, lastName] = name.split(' ');
    return ClassListChild.fromPartial({ studentId: name, firstName, lastName, className, levelId, siteId, coachName });
  };
  const children = [
    child('Ben Aeschlimann', 'Basisstufe', 'k', 'Miriam Hofer'),
    child('Zoé Hug', 'Basisstufe', 'k', 'Lukas Meier'),
    child('Noel Christen', 'Basisstufe', 'u', 'Miriam Hofer'),
    child('Lukas Egli', 'Basisstufe', 'u', ''),
    child('Ida Kälin', '2. Klasse', 'u', 'Lukas Meier', '1'),
    child('Max Meier', '2. Klasse', '', 'Miriam Hofer', '1'),
  ];
  const shape = (list: readonly ClassListChild[], sort: (typeof SORTED)[number] = 'lastName') =>
    levelGroups(list, levels, sites, sort, 'de-CH').map(
      (l) =>
        `${l.name} ${l.count}: ` +
        l.classes.map((c) => `${c.name} ${c.site} [${c.children.map((x) => x.firstName).join(' ')}]`).join(', '),
    );

  it('groups by level and class in the order of the server, a class of two levels in both', () => {
    expect(shape(children)).toEqual([
      'Kindergarten 2: Basisstufe Spielhausen [Ben Zoé]',
      'Unterstufe 3: Basisstufe Spielhausen [Noel Lukas], 2. Klasse Lernwil [Ida]',
      ' 1: 2. Klasse Lernwil [Max]',
    ]);
  });

  it('sorts within the class, whoever has no coach last', () => {
    expect(shape(children, 'coach').slice(0, 2)).toEqual([
      'Kindergarten 2: Basisstufe Spielhausen [Zoé Ben]',
      'Unterstufe 3: Basisstufe Spielhausen [Noel Lukas], 2. Klasse Lernwil [Ida]',
    ]);
    expect(shape(children, 'firstName')[1]).toContain('[Lukas Noel]');
  });

  it('finds in one column or in all of them, and the numbers follow', () => {
    const cases: [string, Searched | '', string][] = [
      ['lukas meier', 'coach', 'Zoé Ida'],
      ['lukas', '', 'Zoé Lukas Ida'],
      ['meier', 'lastName', 'Max'],
      ['zoe', 'firstName', 'Zoé'],
      ['2.', 'class', 'Ida Max'],
      ['unterstufe basis', '', 'Noel Lukas'],
      ['KINDER', 'level', 'Ben Zoé'],
      ['kalin', '', 'Ida'],
      ['xyz', '', ''],
      [' ', 'coach', 'Ben Zoé Noel Lukas Ida Max'],
    ];
    for (const [text, column, want] of cases)
      expect(
        foundChildren(children, text, column, levels)
          .map((c) => c.firstName)
          .join(' '),
        `${text} in ${column}`,
      ).toBe(want);
    expect(shape(foundChildren(children, 'lukas meier', 'coach', levels))).toEqual([
      'Kindergarten 1: Basisstufe Spielhausen [Zoé]',
      'Unterstufe 1: 2. Klasse Lernwil [Ida]',
    ]);
  });
});
