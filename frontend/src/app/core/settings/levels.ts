import { listKey } from './lists';

/**
 * The school's levels (*Stufen*) and the own grade labels as the settings form edits them (slice 1D.16;
 * REQ-CUST-GOV-028, UJ-17.S71, S74, S77, E46, E52). The checks mirror the server's (settings.CleanLevels,
 * settings.CleanGradeLabels), so the form shows every refusal at once, next to its field, before saving.
 */

/** The grades 0 (playgroup) to 12 (the voluntary 10th school year). */
export const GRADE_COUNT = 13;
export const MAX_LEVEL_NAME = 40;
export const MAX_GRADE_LABEL = 30;

/** A level as the form edits it: `key` tells rows apart, `id` is '' for a new one. */
export interface LevelDraft {
  key: number;
  id: string;
  name: string;
  from: number;
  to: number;
}

/** A grade's own label: null means *Standard* (the built-in label), '' an own label still to be typed. */
export interface LabelDraft {
  grade: number;
  own: string | null;
}

export type NameIssue = 'empty' | 'long' | 'duplicate';

/** What is wrong with a level: its name, and its grades (`other` is the earlier level and `grade` the first grade they share). */
export interface LevelIssue {
  name?: NameIssue;
  range?: { kind: 'invalid' } | { kind: 'overlap'; other: LevelDraft; grade: number };
}

export type LabelIssue = { kind: 'empty' } | { kind: 'long' } | { kind: 'taken'; other: number };

/**
 * The built-in labels in de-CH, the language every uniqueness check uses (settings.BuiltinName), already
 * folded: the checks compare ignoring case, and the text itself is never shown (the screens use the
 * dictionaries).
 */
export function builtinDe(grade: number): string {
  if (grade === 0) return 'spielgruppe';
  if (grade <= 2) return 'kindergarten';
  if (grade <= 8) return `${grade - 2}. klasse`;
  if (grade <= 11) return `os ${grade - 2}`;
  return '10. schuljahr';
}

const fold = (s: string) => s.trim().replace(/\s+/g, ' ').toLowerCase();

export function levelDrafts(
  levels: readonly { id: string; name: string; gradeFrom: number; gradeTo: number }[],
): LevelDraft[] {
  return levels.map((l) => ({ key: listKey(), id: l.id, name: l.name, from: l.gradeFrom, to: l.gradeTo }));
}

/** A new level starts at the first grade after the last level (or at the last grade). */
export function newLevel(levels: readonly LevelDraft[]): LevelDraft {
  const next = Math.min(GRADE_COUNT - 1, Math.max(-1, ...levels.map((l) => l.to)) + 1);
  return { key: listKey(), id: '', name: '', from: next, to: next };
}

/** The issues of the levels by row key; an empty record means the list can be saved. */
export function checkLevels(levels: readonly LevelDraft[]): Record<number, LevelIssue> {
  const issues: Record<number, LevelIssue> = {};
  const seen = new Set<string>();
  for (const l of levels) {
    const name = l.name.trim().replace(/\s+/g, ' ');
    const issue: LevelIssue = {};
    if (!name) issue.name = 'empty';
    else if ([...name].length > MAX_LEVEL_NAME) issue.name = 'long';
    else if (seen.has(fold(name))) issue.name = 'duplicate';
    else seen.add(fold(name));
    if (l.from > l.to || l.from < 0 || l.to >= GRADE_COUNT) issue.range = { kind: 'invalid' };
    if (issue.name || issue.range) issues[l.key] = issue;
  }
  const byGrade = [...levels].sort((a, b) => a.from - b.from);
  byGrade.forEach((l, i) => {
    const before = byGrade[i - 1];
    if (before && l.from <= before.to && !issues[l.key]?.range)
      issues[l.key] = { ...issues[l.key], range: { kind: 'overlap', other: before, grade: l.from } };
  });
  return issues;
}

/** The levels in the order of their grades, as the request carries them. */
export function levelRequest(levels: readonly LevelDraft[]) {
  return [...levels]
    .sort((a, b) => a.from - b.from)
    .map((l) => ({ id: l.id, name: l.name.trim().replace(/\s+/g, ' '), gradeFrom: l.from, gradeTo: l.to }));
}

export function labelDrafts(labels: readonly { grade: number; label: string }[]): LabelDraft[] {
  const own = new Map(labels.map((l) => [l.grade, l.label]));
  return Array.from({ length: GRADE_COUNT }, (_, grade) => ({ grade, own: own.get(grade) ?? null }));
}

/** *HarmoS-Bezeichnungen*: the own labels of the grades 1 to 11 become 1H to 11H; 0 and 12 stay as they are. */
export function harmosLabels(labels: readonly LabelDraft[]): LabelDraft[] {
  return labels.map((l) => (l.grade >= 1 && l.grade <= 11 ? { grade: l.grade, own: `${l.grade}H` } : l));
}

/** The issues of the labels by grade: empty, too long, or the same as another grade's effective label. */
export function checkLabels(labels: readonly LabelDraft[]): Record<number, LabelIssue> {
  const issues: Record<number, LabelIssue> = {};
  const effective = (l: LabelDraft) => fold(l.own ?? builtinDe(l.grade));
  for (const l of labels) {
    if (l.own === null) continue;
    const own = l.own.trim().replace(/\s+/g, ' ');
    if (!own) issues[l.grade] = { kind: 'empty' };
    else if ([...own].length > MAX_GRADE_LABEL) issues[l.grade] = { kind: 'long' };
  }
  for (const h of labels) {
    for (const g of labels) {
      if (g.grade >= h.grade || issues[h.grade]) continue;
      // The two built-in Kindergarten labels are exempt while both stay built-in.
      if ((g.own === null && h.own === null) || issues[g.grade]) continue;
      if (effective(g) === effective(h)) issues[h.grade] = { kind: 'taken', other: g.grade };
    }
  }
  return issues;
}

/** The own labels as the request carries them: only the grades that have one. */
export function labelRequest(labels: readonly LabelDraft[]) {
  return labels
    .filter((l) => l.own !== null)
    .map((l) => ({ grade: l.grade, label: (l.own ?? '').trim().replace(/\s+/g, ' ') }));
}

/**
 * "level_in_use:<level name>:<number of grids>:<number of students>": the name may hold colons, the counts are the
 * last two parts; the students are those who hold the level by hand in any school year.
 */
export function levelInUse(message: string): { name: string; grids: number; students: number } | null {
  if (!message.startsWith('level_in_use:')) return null;
  const rest = message.slice('level_in_use:'.length);
  const students = rest.lastIndexOf(':');
  const grids = rest.lastIndexOf(':', students - 1);
  const g = Number(rest.slice(grids + 1, students));
  const n = Number(rest.slice(students + 1));
  return grids > 0 && Number.isInteger(g) && Number.isInteger(n) && g + n > 0
    ? { name: rest.slice(0, grids), grids: g, students: n }
    : null;
}
