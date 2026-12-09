import { Module, ModuleRule, RuleKind } from '../../../../gen/schulkern/epochs/v1/modules';
import type { I18n } from '../../../core/i18n/i18n';
import { gradeLabel } from '../../../core/people/labels';

/** The grades a rule offers: HarmoS 3 (1. Klasse) to 11 (OS 9). */
export const RULE_GRADES: readonly number[] = [3, 4, 5, 6, 7, 8, 9, 10, 11];
const FIRST = RULE_GRADES[0];
const LAST = RULE_GRADES[RULE_GRADES.length - 1];

/** A grade rule (HarmoS numbers); an open end covers playgroup (0) or the 10th year (12). */
export function gradeRule(from: number, to: number): ModuleRule {
  const a = Math.min(Math.max(from, FIRST), LAST);
  const b = Math.max(a, Math.min(to, LAST));
  return {
    kind: RuleKind.RULE_KIND_GRADE_RANGE,
    gradeFrom: a === FIRST ? 0 : a,
    gradeTo: b === LAST ? 12 : b,
    requiredModuleId: '',
    requiredModuleTitle: '',
    requiredModuleCode: '',
  };
}

export function moduleRule(m: Pick<Module, 'id' | 'title' | 'code'>): ModuleRule {
  return {
    kind: RuleKind.RULE_KIND_PREREQUISITE,
    gradeFrom: 0,
    gradeTo: 0,
    requiredModuleId: m.id,
    requiredModuleTitle: m.title,
    requiredModuleCode: m.code,
  };
}

export function agreementRule(): ModuleRule {
  return {
    kind: RuleKind.RULE_KIND_AGREEMENT,
    gradeFrom: 0,
    gradeTo: 0,
    requiredModuleId: '',
    requiredModuleTitle: '',
    requiredModuleCode: '',
  };
}

/** "Ab OS 8", "Bis 4. Klasse", "Nur OS 8", "5. Klasse bis OS 7", "Alle Klassen". */
export function gradeRangeText(i18n: I18n, from: number, to: number): string {
  const a = gradeLabel(i18n, from);
  const b = gradeLabel(i18n, to);
  if (from <= FIRST && to >= LAST) return i18n.t('modules.rules.text.all');
  if (to >= LAST) return i18n.t('modules.rules.text.from', { grade: a });
  if (from <= FIRST) return i18n.t('modules.rules.text.to', { grade: b });
  return from === to
    ? i18n.t('modules.rules.text.only', { grade: a })
    : i18n.t('modules.rules.text.range', { from: a, to: b });
}

/** The rule as the planner reads it. */
export function ruleText(i18n: I18n, r: ModuleRule): string {
  switch (r.kind) {
    case RuleKind.RULE_KIND_GRADE_RANGE:
      return gradeRangeText(i18n, r.gradeFrom, r.gradeTo);
    case RuleKind.RULE_KIND_PREREQUISITE:
      return i18n.t('modules.rules.text.module', { title: r.requiredModuleTitle });
    default:
      return i18n.t('modules.rules.text.agreement');
  }
}

/** "1 Regel", "2 Regeln". */
export function ruleCount(i18n: I18n, n: number): string {
  return n === 1 ? i18n.t('modules.rules.count.one') : i18n.t('modules.rules.count.other', { n });
}

/** The rules of a module in one line: "Ab OS 8 · Holzwerkstatt I besucht". */
export function rulesLine(i18n: I18n, rules: readonly ModuleRule[]): string {
  return rules.map((r) => ruleText(i18n, r)).join(' · ');
}

/**
 * The modules a prerequisite leads through before it leads back to `current`: [required, via…], or null
 * when it does not (UJ-02.E3). `own` are the prerequisites of the module being edited, `all` the
 * stored rules of every module (the server checks the same, in one transaction).
 */
export function cyclePath(
  current: string,
  required: string,
  own: readonly string[],
  all: readonly Module[],
): string[] | null {
  const next = (id: string): string[] =>
    id === current
      ? [...own]
      : (all.find((m) => m.id === id)?.rules ?? [])
          .filter((r) => r.kind === RuleKind.RULE_KIND_PREREQUISITE)
          .map((r) => r.requiredModuleId);
  const walk = (from: string, seen: readonly string[]): string[] | null => {
    for (const id of next(from)) {
      if (id === current) return [from];
      if (!seen.includes(id)) {
        const rest = walk(id, [...seen, id]);
        if (rest) return [from, ...rest];
      }
    }
    return null;
  };
  return walk(required, [required]);
}
