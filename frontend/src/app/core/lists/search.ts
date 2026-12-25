import { computed, signal } from '@angular/core';

/** Letters that no accent makes: "Łukasz" is found with "lukasz", "Yıldız" with "yildiz". */
const PLAIN: Readonly<Record<string, string>> = { đ: 'd', ł: 'l', ı: 'i', ø: 'o', æ: 'ae', œ: 'oe', '\u00df': 'ss' };

/** Text without accents and capital letters: "Zürich" is found with "zurich". */
export function fold(text: string): string {
  return text
    .normalize('NFD')
    .replace(/[\u0300-\u036f]/g, '')
    .toLowerCase()
    .replace(/[đłıøæœ\u00df]/g, (c) => PLAIN[c]!)
    .replace(/\s+/g, ' ')
    .trim();
}

/** The words somebody typed; none for an empty search. */
export const words = (text: string): readonly string[] => fold(text).split(' ').filter(Boolean);

/** Whether every word stands somewhere in the texts, in any order and spelling of capitals and accents. */
export function has(looked: readonly string[], texts: readonly (string | undefined)[]): boolean {
  if (looked.length === 0) return true;
  const where = fold(texts.filter(Boolean).join(' '));
  return looked.every((w) => where.includes(w));
}

/**
 * The search of a list with people (REQ-CUST-GOV-078; UJ-17.S170 to S172): first name, last name and class, for adults the role. It looks only in what the
 * page has already shown her, and lives as long as the page: never kept, in no address and in no log. The page counts and prints what `find` leaves.
 */
export class ListSearch {
  readonly text = signal('');
  private readonly words = computed(() => words(this.text()));
  /** Something is typed that narrows the list. */
  readonly on = computed(() => this.words().length > 0);

  /** The word for a printout of the page, «hofer»; empty without a search. */
  readonly said = computed(() => (this.on() ? `«${this.text().trim()}»` : ''));

  /** The rows that are found, all of them while nothing is typed. Read inside a computed(). */
  find<T>(rows: readonly T[], texts: (row: T) => readonly (string | undefined)[]): readonly T[] {
    const looked = this.words();
    return looked.length === 0 ? rows : rows.filter((r) => has(looked, texts(r)));
  }

  /** What a printout of the list needs: the word for its head and the rows it holds; undefined for the whole list. */
  printed(ids: readonly string[]): { text: string; ids: string[] } | undefined {
    return this.on() ? { text: this.text().trim(), ids: [...new Set(ids)] } : undefined;
  }
}
