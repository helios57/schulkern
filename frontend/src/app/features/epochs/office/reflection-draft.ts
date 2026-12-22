import type { ReflectionCatalog, ReflectionItem } from '../../../../gen/schulkern/epochs/v1/reflections';
import type { I18nKey } from '../../../core/i18n/i18n';

/** The three lists of the reflection as the settings edit them (slice 2F.11; the limits are those of reflections.proto). */
export interface ListKind {
  readonly name: 'scale' | 'statements' | 'questions';
  readonly title: I18nKey;
  /** "Aussage {n}": the label of one entry. */
  readonly item: I18nKey;
  readonly add: I18nKey;
  readonly most: number;
  readonly longest: number;
}

export const LISTS: readonly ListKind[] = [
  {
    name: 'scale',
    title: 'reflection.set.scale',
    item: 'reflection.set.answer.n',
    add: 'reflection.set.answer.add',
    most: 6,
    longest: 30,
  },
  {
    name: 'statements',
    title: 'reflection.set.statements',
    item: 'reflection.set.statement.n',
    add: 'reflection.set.statement.add',
    most: 30,
    longest: 200,
  },
  {
    name: 'questions',
    title: 'reflection.set.questions',
    item: 'reflection.set.question.n',
    add: 'reflection.set.question.add',
    most: 12,
    longest: 300,
  },
];

/** One entry in the form: the text on the screen and the built-in text it came from ("" key for a text of the school). */
export interface Draft {
  readonly id: number;
  readonly text: string;
  readonly key: string;
  readonly builtIn: string;
}

/** The text as the server stores it: on one line, without spaces at its ends. */
export function clean(text: string): string {
  return text.split(/\s+/).filter(Boolean).join(' ');
}

/** What a draft saves: the built-in entry while its text is unchanged, else the school's own text. */
export function toItem(d: Draft): ReflectionItem {
  const text = clean(d.text);
  return d.key && text === d.builtIn ? { key: d.key, text: '' } : { key: '', text };
}

/** The error of each entry of a list, by its index: a missing text, one that is too long, or one that stands above already. */
export function draftErrors(
  drafts: readonly Draft[],
  longest: number,
): ReadonlyMap<number, 'empty' | 'long' | 'double'> {
  const errors = new Map<number, 'empty' | 'long' | 'double'>();
  const seen = new Set<string>();
  drafts.forEach((d, i) => {
    const text = clean(d.text);
    if (!text) errors.set(i, 'empty');
    else if ([...text].length > longest) errors.set(i, 'long');
    else if (seen.has(text)) errors.set(i, 'double');
    seen.add(text);
  });
  return errors;
}

/** The entries of one set that the other does not have, over all three lists: what a newer version added, or dropped. */
export function missingIn(has: ReflectionCatalog, other: ReflectionCatalog): ReflectionItem[] {
  return LISTS.flatMap(({ name }) =>
    has[name].filter((i) => !other[name].some((o) => o.key === i.key && o.text === i.text)),
  );
}

/** Whether two versions hold the same entries in the same order. The IDs may differ: the built-in set gets its ID with the first answer. */
export function sameSet(a: ReflectionCatalog, b: ReflectionCatalog): boolean {
  return LISTS.every(
    ({ name }) =>
      a[name].length === b[name].length &&
      a[name].every((i, n) => i.key === b[name][n]!.key && i.text === b[name][n]!.text),
  );
}

/** The list with the entry at `i` moved by one place. */
export function moved<T>(list: readonly T[], i: number, by: -1 | 1): T[] {
  const out = [...list];
  const j = i + by;
  if (j < 0 || j >= out.length) return out;
  [out[i], out[j]] = [out[j]!, out[i]!];
  return out;
}
