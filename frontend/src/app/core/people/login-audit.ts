import { AuditEntry } from '../../../gen/schulkern/core/v1/people';
import { I18n } from '../i18n/i18n';

/** The entries about the services of the children's logins in the audit trail (issue 398); undefined for an entry of anything else. */
export function loginServiceChange(
  i18n: Pick<I18n, 't'>,
  entry: Pick<AuditEntry, 'action' | 'before' | 'after'>,
): string | undefined {
  if (entry.action !== 'LOGIN_SERVICE_CHANGED') return undefined;
  const { before, after } = entry;
  if (!before) return i18n.t('people.trail.change.loginServiceAdded', { after });
  if (!after) return i18n.t('people.trail.change.loginServiceRemoved', { before });
  return i18n.t('people.trail.change.loginServiceChanged', { before, after });
}
