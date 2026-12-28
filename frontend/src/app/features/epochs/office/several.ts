import { Candidate, OverlapInfo, StudentEnrolResult } from '../../../../gen/schulkern/epochs/v1/enrolments';
import { RuleKind } from '../../../../gen/schulkern/epochs/v1/modules';
import { EnrolmentStatus } from '../../../../gen/schulkern/epochs/v1/plans';
import { Offering } from '../../../../gen/schulkern/epochs/v1/offerings';
import type { I18n, I18nKey } from '../../../core/i18n/i18n';
import { ruleText } from '../teacher/rules';
import { DAYS } from '../teacher/offering-labels';

/** The longest reason the server takes. */
export const MAX_REASON = 500;

/** A student holds a place in the offering already (the pool lists her as confirmed). */
export function holdsPlace(c: Candidate): boolean {
  return c.status === EnrolmentStatus.ENROLMENT_STATUS_CONFIRMED;
}

/** The classes of the pool, by name. */
export function classesOf(pool: readonly Candidate[]): string[] {
  return [...new Set(pool.map((c) => c.className).filter((n) => n !== ''))].sort((a, b) => a.localeCompare(b, 'de'));
}

/**
 * The students a panel lists: by name (a part of it, any case) and by class; the whole-class panel lists only the class
 * it was given. The selection lives apart from the list, so a new search keeps what was picked.
 */
export function listed(pool: readonly Candidate[], query: string, klass: string, wholeClass: boolean): Candidate[] {
  const q = query.trim().toLocaleLowerCase('de');
  if (wholeClass && klass === '') return [];
  return pool.filter(
    (c) => (klass === '' || c.className === klass) && (q === '' || c.name.toLocaleLowerCase('de').includes(q)),
  );
}

/** "Do 13:30–15:45". */
export function overlapSlot(i18n: I18n, o: OverlapInfo): string {
  return o.weekday >= 1 && o.weekday <= 5 ? `${i18n.t(DAYS[o.weekday - 1]!)} ${o.startsAt}–${o.endsAt}` : '';
}

/** One warning of a student's enrolment, as the school reads it: the rule's own text for a rule (*Ab OS 8*). */
export function warningLine(i18n: I18n, code: string, r: StudentEnrolResult, o: Offering): string {
  const rule = (kind: RuleKind) => r.rules.find((x) => x.rule?.kind === kind)?.rule;
  switch (code) {
    case 'RULE_GRADE': {
      const grade = rule(RuleKind.RULE_KIND_GRADE_RANGE);
      return grade ? ruleText(i18n, grade) : i18n.t('epochs.several.warn.RULE_GRADE');
    }
    case 'RULE_PREREQUISITE': {
      const need = rule(RuleKind.RULE_KIND_PREREQUISITE);
      return need ? ruleText(i18n, need) : i18n.t('epochs.several.warn.RULE_PREREQUISITE');
    }
    case 'RULE_AGREEMENT':
      return i18n.t('epochs.several.warn.RULE_AGREEMENT');
    case 'CLASH': {
      const slot = r.overlap ? overlapSlot(i18n, r.overlap) : '';
      const title = r.overlap?.title || i18n.t('epochs.several.warn.ownTime');
      return i18n.t('epochs.several.warn.CLASH', { title: slot ? `${title} (${slot})` : title });
    }
    case 'CAPACITY':
      return i18n.t('epochs.several.warn.CAPACITY', { n: o.enrolled, max: o.fields?.maxParticipants ?? 0 });
    case 'WINDOW_CLOSED':
      return i18n.t('epochs.several.warn.WINDOW_CLOSED');
    default:
      return code;
  }
}

/** Why a student is left out of the run. */
export function skippedLine(i18n: I18n, why: string): string {
  switch (why) {
    case 'enrolled':
      return i18n.t('epochs.several.enrolled');
    case 'other_grid':
    case 'locked_grid':
      return i18n.t('epochs.several.otherGrid');
    case 'other_year':
      return i18n.t('epochs.several.otherYear');
    case 'enrolment_closed':
      return i18n.t('epochs.several.closed');
    default:
      return i18n.t('epochs.several.notEnrolled');
  }
}

/** Why each left-out student cannot be enrolled and what to do about it, by the reason of the preview. */
const WAYS = {
  enrolled: 'epochs.several.none.enrolled',
  other_grid: 'epochs.several.none.otherGrid',
  locked_grid: 'epochs.several.none.lockedGrid',
  other_year: 'epochs.several.none.otherYear',
  not_enrolled: 'epochs.several.none.notEnrolled',
  enrolment_closed: 'epochs.several.none.closed',
} as const satisfies Record<string, I18nKey>;

/**
 * What stands above the button when the run would enrol nobody (issue 360, UJ-17.E101): one line per reason with the
 * names it is about, so a whole class of another grid is one line.
 */
export function nobodyLines(i18n: Pick<I18n, 't'>, results: readonly StudentEnrolResult[]): string[] {
  return (Object.keys(WAYS) as (keyof typeof WAYS)[]).flatMap((why) => {
    const names = results.filter((r) => r.skipped === why).map((r) => r.name);
    return names.length > 0 ? [i18n.t(WAYS[why], { names: names.join(', ') })] : [];
  });
}
