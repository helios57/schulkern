import { I18nKey } from '../i18n/i18n';

/** A room or a site as the form edits it: `key` tells rows apart, `id` is '' for a new one. */
export interface NameDraft {
  key: number;
  id: string;
  name: string;
  inUse: boolean;
  /** How many offerings (a room) or modules (a subject) use it (slice 2A.8). */
  uses?: number;
}

/** A subject as the form edits it; `touched` once the prefix was typed (no more proposals then). */
export interface SubjectDraft extends NameDraft {
  prefix: string;
  touched: boolean;
}

/** The longest name of a room, subject or site the server takes. */
export const MAX_LIST_NAME = 60;

let nextKey = 1;

export function listKey(): number {
  return nextKey++;
}

/** The form of two names compared: "Atelier" and "atelier " are the same. */
export function fold(name: string): string {
  return name.trim().replace(/\s+/g, ' ').toLowerCase();
}

/** The accented letters of the four languages and their base letter (as the server proposes). */
const ACCENTS: Readonly<Record<string, string>> = {
  ä: 'a',
  à: 'a',
  â: 'a',
  á: 'a',
  é: 'e',
  è: 'e',
  ê: 'e',
  ë: 'e',
  ï: 'i',
  î: 'i',
  ì: 'i',
  í: 'i',
  ö: 'o',
  ô: 'o',
  ò: 'o',
  ó: 'o',
  ü: 'u',
  û: 'u',
  ù: 'u',
  ú: 'u',
  ç: 'c',
  ñ: 'n',
};

/** The prefix proposed for a subject's name: its first three letters, without accents, in capitals. */
export function proposePrefix(name: string): string {
  let out = '';
  for (const ch of name.toLowerCase()) {
    const base = ACCENTS[ch] ?? ch;
    if (base >= 'a' && base <= 'z') out += base.toUpperCase();
    if (out.length === 3) break;
  }
  return out;
}

/** Whether a prefix is three letters A–Z (in any case). */
export function validPrefix(prefix: string): boolean {
  return /^[A-Z]{3}$/.test(prefix.trim().toUpperCase());
}

/**
 * The error of each row of a name list (rooms, sites): a missing name once saving was tried, a name
 * an earlier row has always. `duplicate` is the list's own message.
 */
export function nameErrors(
  rows: readonly NameDraft[],
  tried: boolean,
  duplicate: I18nKey,
): Readonly<Record<number, I18nKey>> {
  const out: Record<number, I18nKey> = {};
  const seen = new Set<string>();
  for (const r of rows) {
    const name = fold(r.name);
    if (!name) {
      if (tried) out[r.key] = 'settings.list.nameMissing';
      continue;
    }
    if (name.length > MAX_LIST_NAME) out[r.key] = 'settings.list.nameLong';
    else if (seen.has(name)) out[r.key] = duplicate;
    seen.add(name);
  }
  return out;
}

/** The errors of the subjects: at the name as for rooms, at the prefix when it is not three letters or
 * an earlier row has it. */
export function subjectErrors(
  rows: readonly SubjectDraft[],
  tried: boolean,
): { name: Readonly<Record<number, I18nKey>>; prefix: Readonly<Record<number, I18nKey>> } {
  const name = nameErrors(rows, tried, 'settings.subjects.duplicate');
  const prefix: Record<number, I18nKey> = {};
  const seen = new Set<string>();
  for (const r of rows) {
    const p = r.prefix.trim().toUpperCase();
    if (!validPrefix(p)) {
      if (tried || p.length >= 3) prefix[r.key] = 'settings.subjects.prefixFormat';
      continue;
    }
    if (seen.has(p)) prefix[r.key] = 'settings.subjects.prefixTaken';
    seen.add(p);
  }
  return { name, prefix };
}

/** The entry a server refusal names ("room_duplicate:Atelier" → the last row named Atelier). */
export function rowNamed<T extends NameDraft>(rows: readonly T[], name: string): T | undefined {
  return [...rows].reverse().find((r) => fold(r.name) === fold(name));
}
