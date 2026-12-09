import { I18nKey } from '../i18n/i18n';

/** The palette of subject colours (REQ-CUST-ACAD-036): the numbers 1-12, in the order of the tokens
 * --sk-subject-1 … -12; 0 is no colour. The names are in the shell dictionary. */
export const PALETTE: readonly number[] = [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12];

export const PALETTE_NAMES: Readonly<Record<number, I18nKey>> = {
  0: 'shell.palette.0',
  1: 'shell.palette.1',
  2: 'shell.palette.2',
  3: 'shell.palette.3',
  4: 'shell.palette.4',
  5: 'shell.palette.5',
  6: 'shell.palette.6',
  7: 'shell.palette.7',
  8: 'shell.palette.8',
  9: 'shell.palette.9',
  10: 'shell.palette.10',
  11: 'shell.palette.11',
  12: 'shell.palette.12',
};
