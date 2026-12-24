import { AuditEntry } from '../../../gen/schulkern/core/v1/people';
import { I18n } from '../i18n/i18n';

/** The entries about the emergency list in the audit trail (slice 9B.16): a print names the places and the number of children, never whom. */
export function emergencyListChange(
  i18n: Pick<I18n, 't'>,
  entry: Pick<AuditEntry, 'action' | 'before' | 'after'>,
): string | undefined {
  if (entry.action === 'EMERGENCY_LIST_SETTINGS_CHANGED')
    return i18n.t('people.trail.change.emergencyListFoot', { before: entry.before, after: entry.after });
  if (entry.action !== 'EMERGENCY_LIST_PRINTED') return undefined;
  const f = JSON.parse(entry.after) as {
    site?: string;
    level?: string;
    class?: string;
    only?: boolean;
    children: number;
  };
  return [
    i18n.t('people.audit.list.emergency'),
    f.site,
    f.level,
    f.class,
    f.only ? i18n.t('people.audit.list.emergencyOnly') : '',
    i18n.t(f.children === 1 ? 'people.audit.list.emergencyOne' : 'people.audit.list.emergencyMany', { n: f.children }),
  ]
    .filter(Boolean)
    .join(' · ');
}
