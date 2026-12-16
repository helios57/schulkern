import { GridGradeRule } from '../../../../gen/schulkern/epochs/v1/catalog';

/** One line of the list *Auch sichtbar für*: a stored rule or a new one. */
export interface RuleRow {
  key: number;
  grade: number;
  /** The site the rule is for; "" for every site the grid covers. */
  siteId: string;
  /** A line added on this page and not saved yet. */
  added: boolean;
}

// Keys start at 1: key 0 of the panel's errors is the one that belongs to no line.
let next = 1;

/** The lines of the stored rules. */
export function rowsOf(rules: readonly GridGradeRule[]): RuleRow[] {
  return rules.map((r) => ({ key: next++, grade: r.grade, siteId: r.siteId, added: false }));
}

/** The first grade no line of the same site has yet, or 0. */
export function freeGrade(rows: readonly RuleRow[], siteId: string): number {
  const used = new Set(rows.filter((r) => r.siteId === siteId).map((r) => r.grade));
  for (let g = 0; g <= 12; g++) if (!used.has(g)) return g;
  return 0;
}

/** The list with a new line for the grid's site (the site of a grid of one site, else "" for every site). */
export function withAdded(rows: readonly RuleRow[], siteId: string): RuleRow[] {
  return [...rows, { key: next++, grade: freeGrade(rows, siteId), siteId, added: true }];
}

/** Whether two lines name the same grade for the same site: the server refuses the list. */
export function hasDuplicate(rows: readonly RuleRow[]): boolean {
  return new Set(rows.map((r) => `${r.grade}/${r.siteId}`)).size !== rows.length;
}

/** The rules to send: grade and site of each line. */
export function toSave(rows: readonly RuleRow[]): GridGradeRule[] {
  return rows.map((r) => ({ grade: r.grade, siteId: r.siteId, siteName: '', studentCount: 0, students: [] }));
}

/** Whether the lines differ from the stored rules. */
export function isDirty(rows: readonly RuleRow[], saved: readonly GridGradeRule[]): boolean {
  const key = (g: number, s: string) => `${g}/${s}`;
  const a = rows.map((r) => key(r.grade, r.siteId)).sort();
  const b = saved.map((r) => key(r.grade, r.siteId)).sort();
  return a.length !== b.length || a.some((x, i) => x !== b[i]);
}

/** The stored rule a line stands for, with its students. */
export function storedFor(row: RuleRow, saved: readonly GridGradeRule[]): GridGradeRule | undefined {
  return saved.find((r) => r.grade === row.grade && r.siteId === row.siteId);
}
