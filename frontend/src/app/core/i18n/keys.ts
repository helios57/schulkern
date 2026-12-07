// The keys that exist. The compiler derives them from the de-CH dictionaries (type-only imports:
// nothing of this file reaches the bundle), so `ng build` fails on a key no dictionary holds.
// One line per dictionary; ci/check-locales.mjs fails when a dictionary of src/i18n/de-CH is missing.
import type shell from '../../../i18n/de-CH/shell.json';

interface Dictionaries {
  shell: typeof shell;
}

/** "<feature>.<key>" for every key of every de-CH dictionary, e.g. "shell.start.title". */
export type I18nKey = {
  [Feature in keyof Dictionaries]: `${Feature}.${keyof Dictionaries[Feature] & string}`;
}[keyof Dictionaries];
