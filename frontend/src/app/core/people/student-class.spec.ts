import { describe, expect, it } from 'vitest';
import { Correction, SchoolClass } from '../../../gen/schulkern/core/v1/people';
import { differsFromSource } from './student-class';

const classes = [
  SchoolClass.fromPartial({ id: 'a', name: 'Sonnenklasse', importName: '3./4. Klasse' }),
  SchoolClass.fromPartial({ id: 'b', name: '5./6. Klasse' }),
];
const leo = { imported: true, grade: 5, className: 'Sonnenklasse', corrections: [] as Correction[] };

describe('the class of a child by hand', () => {
  it('needs a reason when the grade or the class differs from the import', () => {
    expect(differsFromSource(leo, classes, 5, 'a')).toBe(false);
    expect(differsFromSource(leo, classes, 6, 'a')).toBe(true);
    expect(differsFromSource(leo, classes, 5, 'b')).toBe(true);
    expect(differsFromSource({ ...leo, imported: false }, classes, 6, 'b')).toBe(false);
  });

  it('needs none back at the values of the import, which knows a renamed class by its old name', () => {
    const corrections = [
      Correction.fromPartial({ field: 'grade', value: '7', sourceValue: '5' }),
      Correction.fromPartial({ field: 'class', value: '5./6. Klasse', sourceValue: '3./4. Klasse' }),
    ];
    const moved = { ...leo, grade: 7, className: '5./6. Klasse', corrections };
    expect(differsFromSource(moved, classes, 5, 'a')).toBe(false);
    expect(differsFromSource(moved, classes, 7, 'a')).toBe(true);
  });
});
