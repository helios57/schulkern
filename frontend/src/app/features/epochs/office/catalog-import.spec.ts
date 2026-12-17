import de from '../../../../i18n/de-CH/epochs.json';
import en from '../../../../i18n/en/epochs.json';
import fr from '../../../../i18n/fr-CH/epochs.json';
import itCH from '../../../../i18n/it-CH/epochs.json';
import { CATALOG_FILES, PROBLEM_CODES } from './catalog-import.api';

describe('catalog import', () => {
  it('names every problem code and what to do about it in all four languages', () => {
    for (const dictionary of [de, fr, itCH, en] as Record<string, string>[]) {
      for (const code of PROBLEM_CODES) {
        expect(dictionary[`import.problem.${code}`], code).toBeTruthy();
        expect(dictionary[`import.todo.${code}`], code).toBeTruthy();
      }
    }
  });

  it('lists the fixed columns of both files with the external ID first', () => {
    expect(CATALOG_FILES.map((f) => f.file)).toEqual(['modules.csv', 'offerings.csv']);
    for (const f of CATALOG_FILES) {
      expect(f.columns[0]).toBe('external_id');
      for (const optional of f.optional) expect(f.columns).toContain(optional);
    }
    expect(CATALOG_FILES[1].columns).toContain('module_external_id');
    expect(CATALOG_FILES[1].optional).not.toContain('module_external_id');
  });
});
