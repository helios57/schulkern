import { Clash, RuleCheck } from '../../../../gen/schulkern/epochs/v1/plans';
import { RuleKind } from '../../../../gen/schulkern/epochs/v1/modules';
import type { I18n } from '../../../core/i18n/i18n';
import { DAYS } from '../teacher/offering-labels';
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
        lines.push(
          `${i18n.t('plan.search.clash')} ${clashList(
            i18n,
            clashes.filter((c) => !c.goes),
          )}`,
        );
        break;
      case 'WINDOW_CLOSED':
        lines.push(i18n.t('plan.warn.closed'));
        break;
    }
  }
  return lines;
}

/**
 * The warnings of a pick that takes choices out of the plan: they are no clash, because they leave in the same step, so they leave the
 * list, and *CLASH* goes when nothing else is left.
 */
export function withoutReplaced(
  warnings: readonly string[],
  clashes: readonly Clash[],
  goes: readonly string[],
): { warnings: string[]; clashes: Clash[] } {
  const left = clashes.filter((c) => !c.goes && !goes.includes(c.enrolmentId));
  return { warnings: warnings.filter((w) => w !== 'CLASH' || left.length > 0), clashes: left };
}

/** "Schulgarten (Do 13:30–14:30), Theater (Do 13:30–15:45)": the clashing choices with their real times. */
export function clashList(i18n: I18n, clashes: readonly Clash[]): string {
  return clashes
    .map((c) =>
      i18n.t('plan.clash.item', { title: c.title, day: i18n.t(DAYS[c.weekday - 1]), start: c.startsAt, end: c.endsAt }),
    )
    .join(', ');
}

/** "Wird dafür entfernt: Malen, Theater": the choices a pick takes out of the plan; "" for none. */
export function goesLine(i18n: I18n, titles: readonly string[]): string {
  return titles.length > 0 ? i18n.t('plan.sheet.goes', { titles: titles.join(', ') }) : '';
}
