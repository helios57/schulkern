import { Clash, RuleCheck } from '../../../../gen/schulkern/epochs/v1/plans';
import { RuleKind } from '../../../../gen/schulkern/epochs/v1/modules';
import type { I18n } from '../../../core/i18n/i18n';
import { ruleText } from '../teacher/rules';

/**
 * The warnings a pick would be saved with (slice 2B.4; DATA-MODEL §4), as the lines the page shows
 * before the tap and the sheet repeats: a rule not met (with the rule's text), *Nur nach Absprache*, a
 * clash with the choices it overlaps and a closed enrolment window. None blocks.
 */
export function warningLines(
  i18n: I18n,
  warnings: readonly string[],
  rules: readonly RuleCheck[],
  clashes: readonly Clash[],
): string[] {
  const unmet = (kind: RuleKind) => rules.filter((r) => r.rule?.kind === kind && !r.met);
  const lines: string[] = [];
  for (const w of warnings) {
    switch (w) {
      case 'RULE_GRADE':
        for (const r of unmet(RuleKind.RULE_KIND_GRADE_RANGE))
          lines.push(i18n.t('plan.warn.rule', { rule: ruleText(i18n, r.rule!) }));
        break;
      case 'RULE_PREREQUISITE':
        for (const r of unmet(RuleKind.RULE_KIND_PREREQUISITE))
          lines.push(i18n.t('plan.warn.rule', { rule: ruleText(i18n, r.rule!) }));
        break;
      case 'RULE_AGREEMENT':
        lines.push(i18n.t('plan.warn.agreement'));
        break;
      case 'CLASH':
        lines.push(`${i18n.t('plan.search.clash')} ${clashes.map((c) => c.title).join(', ')}`);
        break;
      case 'WINDOW_CLOSED':
        lines.push(i18n.t('plan.warn.closed'));
        break;
    }
  }
  return lines;
}
