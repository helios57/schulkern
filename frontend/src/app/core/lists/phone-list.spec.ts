import { PhoneListChild } from '../../../gen/schulkern/core/v1/lists';
import { PhoneKind } from '../../../gen/schulkern/core/v1/people';
import { ChildRow, Column, childRows, found, numberHas, phoneQuery, sorted } from './phone-list';
import { fold } from './search';

const { PHONE_KIND_MOBILE: MOBILE, PHONE_KIND_PRIVATE: PRIVATE, PHONE_KIND_WORK: WORK } = PhoneKind;

// REQ-CUST-GOV-049, UJ-17.S121: who called, and where everybody lives.
describe('the telephone list', () => {
  const home = (street: string, town: string, guardians: string[], phones: string[] = []) => ({
    address: { street, buildingNumber: '8', postalCode: '3600', town, countryCode: 'CH' },
    guardians,
    phones,
  });
  const rows = childRows(
    [
      PhoneListChild.fromPartial({
        studentId: 'mael',
        firstName: 'Mael',
        lastName: 'Wyss',
        className: '3./4. Klasse',
        birthDate: { year: 2016, month: 8, day: 22 },
        mobile: '+41790004370',
        emails: ['mael@example.ch'],
        homes: [home('Bernstrasse', 'Thun', ['Sandra'], ['+41330004345']), home('Hofmatt', 'Lernwil', ['Reto'])],
        persons: [
          {
            id: 's',
            guardian: true,
            role: 'Mutter',
            firstName: 'Sandra',
            lastName: 'Wyss',
            phones: [{ kind: PRIVATE, number: '+41330004345' }],
          },
          {
            id: 'r',
            guardian: true,
            role: 'Vater',
            firstName: 'Reto',
            lastName: 'Wyss',
            phones: [
              { kind: MOBILE, number: '+41790004341' },
              { kind: WORK, number: '+41440004342' },
            ],
            email: 'reto@example.ch',
          },
          {
            id: 'v',
            role: 'Grossmutter',
            firstName: 'Verena Muster',
            phones: [{ kind: MOBILE, number: '+4917000043510' }],
          },
        ],
      }),
      PhoneListChild.fromPartial({
        studentId: 'elodie',
        firstName: 'Élodie',
        lastName: 'Rochat',
        className: 'OS 7/8',
        birthDate: { year: 2013, month: 7, day: 15 },
        homes: [home('Rue du Lac', 'Zürich', ['Valérie'])],
        persons: [{ id: 'x', guardian: true, firstName: 'Valérie', lastName: 'Rochat', email: 'valerie@example.ch' }],
      }),
      PhoneListChild.fromPartial({ studentId: 'neu', firstName: 'Ann', lastName: 'Zett', className: 'OS 10' }),
    ],
    (code) => code,
  );
  const ids = (list: readonly ChildRow[]) => list.map((r) => r.id).join(' ');

  it('shows a person beside the child, and the homes by name only when there are several', () => {
    const mael = rows[0]!;
    expect(mael.persons.map((p) => p.name)).toEqual(['Sandra', 'Reto', 'Verena Muster']);
    expect(mael.homes.map((h) => `${h.who}: ${h.address}`)).toEqual([
      'Sandra: Bernstrasse 8, 3600 Thun',
      'Reto: Hofmatt 8, 3600 Lernwil',
    ]);
    expect(mael.private).toEqual([{ href: 'tel:+41330004345', text: '+41 33 000 43 45' }]);
    expect(mael.facts).toBe('22.08.2016 · 3./4. Klasse');
    expect(rows[1]!.homes[0]!.who).toBe('');
    expect(rows[2]!.homes).toEqual([]);
  });

  it('finds a number in every spelling and from any part of it', () => {
    for (const text of [
      '0790004341',
      '079 000 43 41',
      '+41 79 000 43 41',
      '0041790004341',
      '+41 (0)79 000 43 41',
      '079/000.43-41',
      '43 41',
      '004341',
      // Copied from a letter: a no-break and a narrow space, a real hyphen; "(0)" typed with the country code of 0041.
      '079 000 43 41',
      '079‑000‑4341',
      '0041 (0)79 000 43 41',
    ])
      expect(ids(found(rows, { text, column: '' })), text).toBe('mael');
    // The numbers of other countries, at home and from abroad.
    for (const text of ['+49 170 000 43510', '+49 (0)170 000 43510', '0049 170 00043510', '0170 000 435', '43510'])
      expect(ids(found(rows, { text, column: 'mobile' })), text).toBe('mael');
    for (const text of ['0790004399', '+41 44 000 43 41'])
      expect(ids(found(rows, { text, column: '' })), text).toBe('');
    expect(phoneQuery('43')).toBe('');
    expect(phoneQuery('Zimmer 4341')).toBe('');
    expect(numberHas('+41790004341', phoneQuery('0790'))).toBe(true);
  });

  it('finds words in all columns or in one, without accents and in any order', () => {
    const cases: [string, Column | '', string][] = [
      ['wyss mael', '', 'mael'],
      ['  THUN ', '', 'mael'],
      ['elodie', 'name', 'elodie'],
      ['zurich', 'address', 'elodie'],
      ['zurich', 'name', ''],
      ['verena', 'name', 'mael'],
      ['verena', 'email', ''],
      ['grossmutter', 'role', 'mael'],
      ['reto@', 'email', 'mael'],
      ['2016', 'birth', 'mael'],
      ['os', 'class', 'elodie neu'],
      ['rochat thun', '', ''],
      ['0790004341', 'work', ''],
      ['', 'name', 'mael elodie neu'],
    ];
    for (const [text, column, want] of cases)
      expect(ids(found(rows, { text, column })), `${text} in ${column || 'all'}`).toBe(want);
  });

  it('compares letters without what a keyboard here does not have', () => {
    const cases: [string, string][] = [
      ['Łukasz Đorđević', 'lukasz dordevic'],
      ['Yıldız', 'yildiz'],
      ['Søren', 'soren'],
      ['Zürich  Süd', 'zurich sud'],
      ['a b', 'a b'],
    ];
    for (const [text, want] of cases) expect(fold(text), text).toBe(want);
  });

  it('sorts by every column, whoever has nothing there last in both directions', () => {
    const cases: [Column, string, string][] = [
      ['name', 'elodie mael neu', 'neu mael elodie'],
      ['birth', 'elodie mael neu', 'mael elodie neu'],
      ['class', 'mael elodie neu', 'neu elodie mael'],
      ['address', 'mael elodie neu', 'elodie mael neu'],
      ['email', 'mael elodie neu', 'elodie mael neu'],
      ['mobile', 'mael elodie neu', 'mael elodie neu'],
    ];
    for (const [column, up, down] of cases) {
      expect(ids(sorted(rows, column, false, 'de-CH')), column).toBe(up);
      expect(ids(sorted(rows, column, true, 'de-CH')), `${column} down`).toBe(down);
    }
  });
});
