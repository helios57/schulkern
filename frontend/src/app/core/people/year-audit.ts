import { AuditEntry } from '../../../gen/schulkern/core/v1/people';
import { I18n, I18nKey } from '../i18n/i18n';
import { gradeLabel } from './labels';

/** What the office set in a school year in preparation (slice 11A.2b) as the audit trail shows it; undefined for an entry of anything else. */
export function yearChange(
  i18n: Pick<I18n, 't'>,
  entry: Pick<AuditEntry, 'action' | 'field' | 'before' | 'after'>,
): string | undefined {
  const arrow = (text: (stored: string) => string) => `${text(entry.before)} → ${text(entry.after)}`;
  switch (entry.action) {
    case 'YEAR_STUDENT_SET':
      return arrow((v) => yearChoice(i18n, v));
    case 'YEAR_GROUP_MOVED':
      return arrow((v) => group(i18n, v));
    case 'YEAR_CLASS_SET':
      return arrow((v) => schoolClass(i18n, v));
    case 'YEAR_RESET': {
      if (entry.field === 'year_removed') return i18n.t('people.trail.year.removed', { value: entry.before });
      const [choices = '0', moves = '0', classes = '0'] = entry.before.split('|');
      return i18n.t('people.trail.year.reset', { choices, moves, classes });
    }
  }
  return undefined;
}

/** A setting of the preparation (slice 11A.2c); undefined for any other setting. */
export function yearSetting(
  i18n: Pick<I18n, 't'>,
  entry: Pick<AuditEntry, 'field' | 'before' | 'after'>,
): string | undefined {
  const { before, after } = entry;
  switch (entry.field) {
    case 'year_last_grade':
      return i18n.t('people.audit.yearLastGrade', {
        before: gradeLabel(i18n, Number(before)),
        after: gradeLabel(i18n, Number(after)),
      });
    case 'year_coach_rule':
      return i18n.t(after === 'KEEP' ? 'people.audit.yearCoach.keep' : 'people.audit.yearCoach.open');
    case 'year_check_weeks':
      return i18n.t(after === 'true' ? 'people.audit.yearWeeks.on' : 'people.audit.yearWeeks.off');
    case 'year_release_wait':
      return i18n.t('people.audit.yearWait', { before, after });
  }
  return undefined;
}

const FIELDS: Readonly<Record<string, I18nKey>> = {
  class: 'people.trail.year.class',
  level: 'people.trail.year.level',
  coach: 'people.trail.year.coach',
};

/** "goes:true|grade:4|class:3./4. Klasse": what stands by hand for a child; empty: the proposal. */
export function yearChoice(i18n: Pick<I18n, 't'>, stored: string): string {
  if (!stored) return i18n.t('people.trail.year.proposal');
  return stored
    .split('|')
    .map((part) => {
      const at = part.indexOf(':');
      const [field, value] = [part.slice(0, at), part.slice(at + 1)];
      if (field === 'goes') return i18n.t(value === 'true' ? 'people.trail.year.goes' : 'people.trail.year.stays');
      if (field === 'grade') return i18n.t('people.trail.year.grade', { value: gradeLabel(i18n, Number(value)) });
      const key = FIELDS[field];
      return key ? i18n.t(key, { value: value || i18n.t('people.trail.year.open') }) : part;
    })
    .join(', ');
}

/** "OS 7/8|11|OS 9": the class of today, the grade they reach, the class of the new year (empty: open). */
function group(i18n: Pick<I18n, 't'>, stored: string): string {
  const [from = '', grade = '0', to = ''] = stored.split('|');
  return `${from}, ${gradeLabel(i18n, Number(grade))}: ${to || i18n.t('people.trail.year.open')}`;
}

/** "OS 9|Schulhaus|Simon Hunziker|12": a class of the new year; empty: none. */
function schoolClass(i18n: Pick<I18n, 't'>, stored: string): string {
  if (!stored) return i18n.t('people.trail.year.none');
  const [name, site, teacher, places] = stored.split('|');
  return [name, site, teacher, places && i18n.t('people.trail.year.places', { value: places })]
    .filter(Boolean)
    .join(', ');
}
