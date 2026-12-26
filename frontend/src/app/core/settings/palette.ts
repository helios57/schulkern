import { I18nKey } from '../i18n/i18n';

/** The palette of subject colours (REQ-CUST-ACAD-036): the numbers 1-12, in the order of the tokens
 * --sk-subject-1 … -12; 0 is no colour. The names are in the dictionary of the people. */
export const PALETTE: readonly number[] = [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12];

export const PALETTE_NAMES: Readonly<Record<number, I18nKey>> = {
  0: 'people.palette.0',
  1: 'people.palette.1',
  2: 'people.palette.2',
  3: 'people.palette.3',
  4: 'people.palette.4',
  5: 'people.palette.5',
  6: 'people.palette.6',
  7: 'people.palette.7',
  8: 'people.palette.8',
  9: 'people.palette.9',
  10: 'people.palette.10',
  11: 'people.palette.11',
  12: 'people.palette.12',
};
