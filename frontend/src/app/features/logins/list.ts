import { LoginState, LoginStudent } from '../../../gen/schulkern/logins/v1/logins';
import type { Place, PlaceChoice } from '../../core/lists/place-filter';

/** What the lists of the logins are narrowed to; '' is all. */
export interface Narrowed extends PlaceChoice {
  readonly classId: string;
  readonly text: string;
}

export const ALL: Narrowed = { siteId: '', levelId: '', classId: '', text: '' };

const plain = (s: string) =>
  s
    .normalize('NFD')
    .replace(/\p{Diacritic}/gu, '')
    .toLowerCase();

const fits = (s: LoginStudent, f: Narrowed) =>
  (!f.siteId || s.siteId === f.siteId) &&
  (!f.levelId || s.levelId === f.levelId) &&
  (!f.classId || s.classId === f.classId);

/** Whether every word of the search begins a part of the child's name. */
function named(s: LoginStudent, text: string): boolean {
  const parts = plain(`${s.firstName} ${s.lastName}`).split(/[\s-]+/);
  return plain(text)
    .split(/\s+/)
    .filter(Boolean)
    .every((word) => parts.some((p) => p.startsWith(word)));
}

/** From how many letters on a teacher's search finds the children she may not open, too: then the page says who helps. */
export const OTHERS_FROM = 2;

/** The children of the overview: those she may open, and for a search of two letters or more also the others whose name fits. */
export function shownStudents(all: readonly LoginStudent[], f: Narrowed): LoginStudent[] {
  const others = f.text.trim().length >= OTHERS_FROM;
  return all.filter((s) => (s.readable || others) && fits(s, f) && named(s, f.text));
}

/** The classes of the children a site and a level leave, by name. */
export function classesOf(all: readonly LoginStudent[], f: PlaceChoice): Place[] {
  const there = all.filter((s) => fits(s, { ...ALL, siteId: f.siteId, levelId: f.levelId }));
  const found = new Map(there.map((s) => [s.classId, s.className]));
  return [...found]
    .map(([id, name]) => ({ id, name }))
    .sort((a, b) => a.name.localeCompare(b.name, 'de-CH', { numeric: true }));
}

/** How many of a child's logins are complete, and of how many. */
export const fullOf = (s: LoginStudent) => ({
  full: s.logins.filter((l) => l.state === LoginState.LOGIN_STATE_FULL).length,
  count: s.logins.length,
});
