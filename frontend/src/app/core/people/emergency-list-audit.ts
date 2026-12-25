import { AuditEntry } from '../../../gen/schulkern/core/v1/people';
import { I18n } from '../i18n/i18n';

/** How long the diagnoses stay after a child left (slice 9B.17). */
const stay = (i18n: Pick<I18n, 't'>, years: string): string =>
  i18n.t(Number(years) ? 'people.audit.diagnoses.years' : 'people.audit.diagnoses.never', { n: years });

/** The entries about the emergency list and the diagnoses in the audit trail (slices 9B.16, 9B.17): a print names the places and the number of children, never whom. */
export function emergencyListChange(
  i18n: Pick<I18n, 't'>,
  entry: Pick<AuditEntry, 'action' | 'before' | 'after'>,
): string | undefined {
  if (entry.action === 'EMERGENCY_LIST_SETTINGS_CHANGED')
    return i18n.t('people.trail.change.emergencyListFoot', { before: entry.before, after: entry.after });
  if (entry.action === 'DIAGNOSIS_SETTINGS_CHANGED')
    return i18n.t('people.trail.change.emergencyListFoot', {
      before: stay(i18n, entry.before),
      after: stay(i18n, entry.after),
    });
  const diagnoses = entry.action === 'DIAGNOSES_PRINTED';
  if (entry.action !== 'EMERGENCY_LIST_PRINTED' && !diagnoses) return undefined;
  const f = JSON.parse(entry.after) as {
    site?: string;
    level?: string;
    class?: string;
    only?: boolean;
    children: number;
    searched?: boolean;
  };
  return [
    i18n.t(diagnoses ? 'people.audit.list.diagnoses' : 'people.audit.list.emergency'),
    f.site,
    f.level,
    f.class,
    f.only ? i18n.t('people.audit.list.emergencyOnly') : '',
    i18n.t(f.children === 1 ? 'people.audit.list.emergencyOne' : 'people.audit.list.emergencyMany', { n: f.children }),
    f.searched ? i18n.t('people.export.audit.searched') : '',
  ]
    .filter(Boolean)
    .join(' · ');
}
